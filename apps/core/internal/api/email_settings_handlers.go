package api

import (
	"orion/core/internal/utils"

	"github.com/gin-gonic/gin"
)

// swag resolves utils.APIResponse through this file's imports.
var _ utils.APIResponse

// getEmailSettings Email transport and sender.
// @Summary      Get email settings
// @Description  Which transport sends mail (Resend, the legacy SMTP fallback, or off), whether a Resend API key is set (only a mask is returned, never the key), where each value comes from (settings, env or none), the environment defaults, and the sender. Resend only sends from a domain verified in the Resend dashboard.
// @Tags         settings
// @Produce      json
// @Security     BearerAuth
// @ID           getEmailSettings
// @Success      200  {object}  utils.APIResponse{data=EmailSettings}
// @Router       /v1/settings/email [get]
func (s *Server) getEmailSettings(c *gin.Context) { s.getEmailSettingsImpl(c) }

// updateEmailSettings Set the Resend API key and sender.
// @Summary      Update email settings
// @Description  Send only the fields to change. The Resend API key is stored encrypted and takes effect on the API and the Worker without a restart. Saved values override ORION_RESEND_API_KEY, ORION_EMAIL_FROM, ORION_EMAIL_FROM_NAME and ORION_EMAIL_REPLY_TO, which are only defaults; an empty value clears the saved one so the environment applies again. Not available to API tokens.
// @Tags         settings
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @ID           updateEmailSettings
// @Param        request  body      EmailSettingsRequest  true  "Fields to change"
// @Success      200  {object}  utils.APIResponse{data=EmailSettings}
// @Failure      400  {object}  utils.APIResponse
// @Failure      403  {object}  utils.APIResponse
// @Router       /v1/settings/email [put]
func (s *Server) updateEmailSettings(c *gin.Context) { s.updateEmailSettingsImpl(c) }

// sendTestEmail Send a test email.
// @Summary      Send a test email
// @Description  Sends the built-in test template to one address through the configured Resend setup and returns the Resend message id. On failure the message carries Resend's own error, for example an unverified sending domain. Not available to API tokens.
// @Tags         settings
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @ID           sendTestEmail
// @Param        request  body      EmailTestRequest  true  "Recipient"
// @Success      200  {object}  utils.APIResponse{data=EmailTestResult}
// @Failure      400  {object}  utils.APIResponse
// @Failure      403  {object}  utils.APIResponse
// @Failure      502  {object}  utils.APIResponse
// @Router       /v1/settings/email/test [post]
func (s *Server) sendTestEmail(c *gin.Context) { s.sendTestEmailImpl(c) }
