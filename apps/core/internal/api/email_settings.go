package api

import (
	"net/http"
	"net/mail"
	"orion/core/internal/service"
	"orion/core/internal/utils"
	"strings"

	"github.com/gin-gonic/gin"
)

// EmailSettings is the email setup. Resend is the default transport; the Resend API key is never returned, only a mask (and no mask at all for API-token callers).
type EmailSettings struct {
	// Provider is the transport in use: resend, smtp (legacy fallback) or off.
	Provider string `json:"provider" enums:"resend,smtp,off"`
	// KeyConfigured is true when a Resend API key is set.
	KeyConfigured bool `json:"key_configured"`
	// KeyMask is the key with its middle hidden, for example re_****abcd.
	KeyMask string `json:"key_mask,omitempty" example:"re_****abcd"`
	// KeySource is environment (ORION_RESEND_API_KEY, read-only here) or settings.
	KeySource string `json:"key_source,omitempty" enums:"settings,environment"`
	// From is the sender, for example Orion <alerts@example.com>. Its domain must be verified in Resend.
	From       string `json:"from" example:"Orion <alerts@example.com>"`
	FromSource string `json:"from_source,omitempty" enums:"settings,environment"`
	ReplyTo    string `json:"reply_to" example:"support@example.com"`
	// FromDomain is the domain of From, shown with the hint that it must be verified in Resend.
	FromDomain string `json:"from_domain,omitempty" example:"example.com"`
	// SMTPFallback is true when the legacy ORION_ALERT_SMTP_* variables are set; they are used only when no Resend key is set.
	SMTPFallback bool `json:"smtp_fallback"`
}

// EmailSettingsRequest changes the saved email setup. Omitted fields are kept; an empty resend_api_key removes the saved key.
type EmailSettingsRequest struct {
	ResendAPIKey *string `json:"resend_api_key"`
	From         *string `json:"from"`
	ReplyTo      *string `json:"reply_to"`
}

// EmailTestRequest names the address that receives the test email.
type EmailTestRequest struct {
	To string `json:"to" example:"you@example.com"`
}

// EmailTestResult is returned after a successful test send.
type EmailTestResult struct {
	MessageID string `json:"message_id" example:"49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"`
}

func (s *Server) emailSettingsResponse(c *gin.Context) EmailSettings {
	email := s.cfg.Email()
	mask := service.MaskEmailKey(email.APIKey)
	if isAPITokenCaller(c) {
		mask = "" // API tokens learn only whether a key is set, never part of it
	}
	out := EmailSettings{Provider: email.Provider, KeyConfigured: email.APIKey != "", KeyMask: mask, KeySource: email.KeySource,
		From: email.From, FromSource: email.FromSource, ReplyTo: email.ReplyTo, SMTPFallback: strings.TrimSpace(s.cfg.AlertSMTPHost) != ""}
	if addr, err := mail.ParseAddress(email.From); err == nil {
		if _, domain, ok := strings.Cut(addr.Address, "@"); ok {
			out.FromDomain = domain
		}
	}
	return out
}

func (s *Server) getEmailSettingsImpl(c *gin.Context) {
	s.applyEmailSettings()
	utils.SuccessResponse(c, http.StatusOK, "Email settings retrieved", s.emailSettingsResponse(c))
}

// applyEmailSettings refreshes the saved setup in this process.
// On a database error the override already applied is kept.
func (s *Server) applyEmailSettings() {
	override, err := service.LoadEmailOverride(s.db, func(msg string) { s.logger.Warn(msg) })
	if err != nil {
		s.logger.Warn("Could not refresh the saved email settings; keeping the previous ones", "error", err)
		return
	}
	s.cfg.SetEmailOverride(override)
}

func (s *Server) updateEmailSettingsImpl(c *gin.Context) {
	if !s.requireSession(c) {
		return
	}
	var req EmailSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.BadRequest(c, "Invalid email settings payload")
		return
	}
	if req.ResendAPIKey != nil {
		if s.cfg.ResendAPIKey != "" {
			utils.BadRequest(c, "The Resend API key is set by ORION_RESEND_API_KEY and cannot be changed here. Remove that variable to manage it in Settings.")
			return
		}
		key := strings.TrimSpace(*req.ResendAPIKey)
		if key != "" && (!strings.HasPrefix(key, "re_") || len(key) > 200 || strings.ContainsAny(key, " \t\r\n")) {
			utils.BadRequest(c, "resend_api_key must be a Resend API key starting with re_")
			return
		}
		req.ResendAPIKey = &key
	}
	if req.From != nil {
		if s.cfg.EmailFrom != "" {
			utils.BadRequest(c, "The sender is set by ORION_EMAIL_FROM and cannot be changed here.")
			return
		}
		value := strings.TrimSpace(*req.From)
		if _, err := mail.ParseAddress(value); value != "" && (err != nil || strings.ContainsAny(value, "\r\n")) {
			utils.BadRequest(c, "from must be an email address, for example Orion <alerts@example.com>")
			return
		}
		req.From = &value
	}
	if req.ReplyTo != nil {
		value := strings.TrimSpace(*req.ReplyTo)
		if _, err := mail.ParseAddress(value); value != "" && err != nil {
			utils.BadRequest(c, "reply_to must be an email address")
			return
		}
		req.ReplyTo = &value
	}
	saved, err := service.SaveEmailSettings(s.db, service.EmailSettingsUpdate{APIKey: req.ResendAPIKey, From: req.From, ReplyTo: req.ReplyTo})
	if err != nil {
		utils.InternalError(c, "Failed to save email settings", err)
		return
	}
	s.cfg.SetEmailOverride(saved)
	s.logger.Info("Email settings changed", "actor", frontendActorID(c), "provider", s.cfg.Email().Provider)
	utils.SuccessResponse(c, http.StatusOK, "Email settings saved", s.emailSettingsResponse(c))
}

func (s *Server) sendTestEmailImpl(c *gin.Context) {
	if !s.requireSession(c) {
		return
	}
	if !s.testRunLimiter.Allow("email-test") {
		utils.ErrorResponse(c, http.StatusTooManyRequests, "Too many test emails; wait a minute", nil)
		return
	}
	var req EmailTestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.BadRequest(c, "Invalid test email payload")
		return
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(req.To))
	if err != nil || addr.Name != "" {
		utils.BadRequest(c, "to must be an email address")
		return
	}
	s.applyEmailSettings()
	id, err := service.SendEmailTest(s.cfg, addr.Address)
	if err != nil {
		utils.ErrorResponse(c, http.StatusBadGateway, err.Error(), nil)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, "Test email sent", EmailTestResult{MessageID: id})
}
