package config

import (
	"net/mail"
	"strings"
	"sync"
	"sync/atomic"
)

// Email provider names reported by Config.Email.
const (
	EmailProviderResend = "resend"
	EmailProviderSMTP   = "smtp"
	EmailProviderOff    = "off"
)

// EmailOverride is the email setup saved in Settings. The Worker refreshes it from SQLite,
// like the Public Core URL, so the Resend key never has to be duplicated into its environment.
type EmailOverride struct {
	ResendAPIKey string
	From         string
	ReplyTo      string
	// LinkSecret signs alert email links when neither ORION_ALERT_EMAIL_SECRET nor ORION_JWT_SECRET is set.
	LinkSecret string
}

type emailBox struct{ v atomic.Pointer[EmailOverride] }

var emailBoxMu sync.Mutex

func (c *Config) emailBox() *emailBox {
	emailBoxMu.Lock()
	defer emailBoxMu.Unlock()
	if c.emailOverride == nil {
		c.emailOverride = &emailBox{}
	}
	return c.emailOverride
}

// SetEmailOverride applies the email setup saved in Settings.
func (c *Config) SetEmailOverride(o EmailOverride) { c.emailBox().v.Store(&o) }

func (c *Config) savedEmail() EmailOverride {
	if v := c.emailBox().v.Load(); v != nil {
		return *v
	}
	return EmailOverride{}
}

// EmailLinkSecret is the persisted fallback secret for signing email links ("" until Settings is loaded).
func (c *Config) EmailLinkSecret() string { return c.savedEmail().LinkSecret }

// EmailSettings is the effective email setup. Environment values win over Settings.
type EmailSettings struct {
	// Provider is resend, smtp (the legacy fallback) or off.
	Provider string
	APIKey   string
	// KeySource is environment, settings or empty.
	KeySource string
	From      string
	FromName  string
	ReplyTo   string
	// FromSource is environment, settings or empty.
	FromSource string
}

// Email resolves the effective email setup: a Resend key (environment, else Settings) means Resend,
// else the legacy SMTP variables mean SMTP, else mail is off.
func (c *Config) Email() EmailSettings {
	saved := c.savedEmail()
	out := EmailSettings{FromName: c.EmailFromName, ReplyTo: c.EmailReplyTo, From: c.EmailFrom}
	if out.FromName == "" {
		out.FromName = "Orion"
	}
	switch {
	case strings.TrimSpace(c.ResendAPIKey) != "":
		out.APIKey, out.KeySource = strings.TrimSpace(c.ResendAPIKey), "environment"
	case saved.ResendAPIKey != "":
		out.APIKey, out.KeySource = saved.ResendAPIKey, "settings"
	}
	if out.From != "" {
		out.FromSource = "environment"
	} else if saved.From != "" {
		out.From, out.FromSource = saved.From, "settings"
	}
	if out.ReplyTo == "" {
		out.ReplyTo = saved.ReplyTo
	}
	switch {
	case out.APIKey != "":
		out.Provider = EmailProviderResend
	case strings.TrimSpace(c.AlertSMTPHost) != "" || (c.PublicStatusMailEnabled && strings.TrimSpace(c.PublicStatusMailHost) != ""):
		out.Provider = EmailProviderSMTP
	default:
		out.Provider = EmailProviderOff
	}
	return out
}

// FromAddress formats the sender as "Name <address>". It fails when no valid sender is set.
func (e EmailSettings) FromAddress() (*mail.Address, error) {
	parsed, err := mail.ParseAddress(strings.TrimSpace(e.From))
	if err != nil {
		return nil, err
	}
	if parsed.Name == "" {
		parsed.Name = e.FromName
	}
	return parsed, nil
}

// validateStatusMailTransport checks the subscriber mail transport at startup. A Resend key in the
// environment, or no SMTP settings at all (Resend from Settings is intended), skips the SMTP checks.
func (c *Config) validateStatusMailTransport() error {
	if strings.TrimSpace(c.ResendAPIKey) != "" {
		if strings.TrimSpace(c.EmailFrom) != "" {
			if _, err := mail.ParseAddress(c.EmailFrom); err != nil {
				return &ValidationError{Msg: "ORION_EMAIL_FROM must be a valid email address"}
			}
		}
		return nil
	}
	if strings.TrimSpace(c.PublicStatusMailHost) == "" && strings.TrimSpace(c.PublicStatusMailUsername) == "" &&
		strings.TrimSpace(c.PublicStatusMailPassword) == "" && strings.TrimSpace(c.PublicStatusMailFromEmail) == "" {
		return nil
	}
	return c.validateStatusMailSMTP()
}

func (c *Config) validateStatusMailSMTP() error {
	{
		if strings.TrimSpace(c.PublicStatusMailHost) == "" {
			return &ValidationError{Msg: "ORION_PUBLIC_STATUS_MAIL_HOST is required when ORION_PUBLIC_STATUS_MAIL_ENABLED is true"}
		}
		if c.PublicStatusMailPort <= 0 {
			return &ValidationError{Msg: "ORION_PUBLIC_STATUS_MAIL_PORT must be > 0 when ORION_PUBLIC_STATUS_MAIL_ENABLED is true"}
		}
		if strings.TrimSpace(c.PublicStatusMailFromEmail) == "" {
			return &ValidationError{Msg: "ORION_PUBLIC_STATUS_MAIL_FROM_EMAIL is required when ORION_PUBLIC_STATUS_MAIL_ENABLED is true"}
		}
		if _, err := mail.ParseAddress(strings.TrimSpace(c.PublicStatusMailFromEmail)); err != nil {
			return &ValidationError{Msg: "ORION_PUBLIC_STATUS_MAIL_FROM_EMAIL must be a valid email address"}
		}
		if strings.TrimSpace(c.PublicStatusMailReplyTo) != "" {
			if _, err := mail.ParseAddress(strings.TrimSpace(c.PublicStatusMailReplyTo)); err != nil {
				return &ValidationError{Msg: "ORION_PUBLIC_STATUS_MAIL_REPLY_TO must be a valid email address"}
			}
		}
	}
	return nil
}
