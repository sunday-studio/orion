package api

import (
	"orion/core/internal/utils"

	"github.com/gin-gonic/gin"
)

// swag resolves utils.APIResponse through this file's imports.
var _ utils.APIResponse

// getLogSilenceAlert returns an app's silence alert.
// @Summary      Get an app's silence alert
// @Description  The opt-in alert that fires when the app sends no logs for the threshold. Returns `state` off when no rule is enabled, with the default threshold, so the UI can render one card. `silent_for_seconds` counts from the last log, or from when the alert was enabled if the app never sent one.
// @Tags         logs
// @Produce      json
// @Security     BearerAuth
// @ID           getLogSilenceAlert
// @Param        id   path      string  true  "App ID"
// @Success      200  {object}  utils.APIResponse{data=LogSilenceAlert}
// @Failure      401  {object}  utils.APIResponse
// @Failure      404  {object}  utils.APIResponse
// @Router       /v1/apps/{id}/silence-alert [get]
func (s *Server) getLogSilenceAlert(c *gin.Context) { s.getLogSilenceAlertImpl(c) }

// putLogSilenceAlert turns an app's silence alert on or off.
// @Summary      Set an app's silence alert
// @Description  Creates, updates, enables or disables the app's single silence rule (a log alert rule in `silence` mode). `threshold_seconds` is 300 to 604800 and defaults to 3600. Enabling gives one full threshold of grace; an app that never sent a log fires one threshold after enabling. Disabling resolves the open incident.
// @Tags         logs
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @ID           setLogSilenceAlert
// @Param        id       path      string                   true  "App ID"
// @Param        request  body      LogSilenceAlertRequest   true  "Silence alert settings"
// @Success      200  {object}  utils.APIResponse{data=LogSilenceAlert}
// @Failure      400  {object}  utils.APIResponse
// @Failure      401  {object}  utils.APIResponse
// @Failure      404  {object}  utils.APIResponse
// @Router       /v1/apps/{id}/silence-alert [put]
func (s *Server) putLogSilenceAlert(c *gin.Context) { s.putLogSilenceAlertImpl(c) }
