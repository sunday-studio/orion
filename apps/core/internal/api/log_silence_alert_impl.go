package api

import (
	"errors"
	"net/http"
	"orion/core/internal/db"
	"orion/core/internal/service"
	"orion/core/internal/utils"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// loadSilenceRule returns the app's silence rule, or nil when none exists.
func (s *Server) loadSilenceRule(appID string) (*db.LogAlertRule, error) {
	var rule db.LogAlertRule
	err := s.db.Where("app_id = ? AND mode = ?", appID, service.LogAlertModeSilence).First(&rule).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *Server) silenceAlertView(app db.App, rule *db.LogAlertRule, now time.Time) LogSilenceAlert {
	out := LogSilenceAlert{AppID: app.ID, ThresholdSeconds: service.LogSilenceDefaultSeconds, State: "off", LastIngestAt: app.LastIngestAt}
	if rule == nil {
		return out
	}
	out.RuleID, out.ThresholdSeconds, out.Enabled = rule.ID, rule.WindowSeconds, rule.Enabled
	if !rule.Enabled {
		return out
	}
	out.State = rule.State
	reference := rule.CreatedAt
	if app.LastIngestAt != nil && app.LastIngestAt.After(reference) {
		reference = *app.LastIngestAt
	}
	silent := int(max(now.Sub(reference), 0) / time.Second)
	out.SilentForSeconds = &silent
	if rule.State == "firing" && rule.MonitorID != "" {
		var monitor db.Monitor
		if s.db.Select("id", "active_incident_id").Where("id = ?", rule.MonitorID).First(&monitor).Error == nil && monitor.ActiveIncidentID != "" {
			out.IncidentID = monitor.ActiveIncidentID
		}
	}
	return out
}

func (s *Server) getLogSilenceAlertImpl(c *gin.Context) {
	app, ok := s.loadApp(c)
	if !ok {
		return
	}
	rule, err := s.loadSilenceRule(app.ID)
	if err != nil {
		utils.InternalError(c, "Failed to load the silence alert", err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, "Silence alert retrieved successfully", s.silenceAlertView(app, rule, time.Now().UTC()))
}

func (s *Server) putLogSilenceAlertImpl(c *gin.Context) {
	app, ok := s.loadApp(c)
	if !ok {
		return
	}
	var req LogSilenceAlertRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		utils.BadRequest(c, "enabled is required")
		return
	}
	rule, err := s.loadSilenceRule(app.ID)
	if err != nil {
		utils.InternalError(c, "Failed to load the silence alert", err)
		return
	}
	now := time.Now().UTC()
	if req.ThresholdSeconds != nil && (*req.ThresholdSeconds < service.LogSilenceMinSeconds || *req.ThresholdSeconds > service.LogSilenceMaxSeconds) {
		utils.BadRequest(c, "threshold_seconds must be between 300 and 604800")
		return
	}
	if rule == nil {
		if !*req.Enabled {
			utils.SuccessResponse(c, http.StatusOK, "Silence alert updated", s.silenceAlertView(app, nil, now))
			return
		}
		threshold := service.LogSilenceDefaultSeconds
		if req.ThresholdSeconds != nil {
			threshold = *req.ThresholdSeconds
		}
		rule = &db.LogAlertRule{ID: utils.GenerateID("log_alert"), Name: "No logs from " + app.Name, AppID: app.ID, Mode: service.LogAlertModeSilence,
			WindowSeconds: threshold, Enabled: true, State: "ok", CreatedAt: now, UpdatedAt: now}
		if err := s.db.Create(rule).Error; err != nil {
			utils.InternalError(c, "Failed to create the silence alert", err)
			return
		}
	} else {
		wasEnabled := rule.Enabled
		if req.ThresholdSeconds != nil {
			rule.WindowSeconds = *req.ThresholdSeconds
		}
		rule.Name = "No logs from " + app.Name
		switch {
		case wasEnabled && !*req.Enabled:
			if err := s.logAlertService().Retire(rule, now); err != nil {
				utils.InternalError(c, "Failed to resolve the rule's incident", err)
				return
			}
			rule.State = "ok"
		case !wasEnabled && *req.Enabled:
			// Re-enabling starts a fresh grace period of one full threshold.
			rule.CreatedAt, rule.State = now, "ok"
		}
		rule.Enabled, rule.UpdatedAt = *req.Enabled, now
		if err := s.db.Model(&db.LogAlertRule{}).Where("id = ?", rule.ID).Updates(map[string]any{
			"name": rule.Name, "window_seconds": rule.WindowSeconds, "enabled": rule.Enabled,
			"state": rule.State, "created_at": rule.CreatedAt, "updated_at": rule.UpdatedAt,
		}).Error; err != nil {
			utils.InternalError(c, "Failed to update the silence alert", err)
			return
		}
	}
	utils.SuccessResponse(c, http.StatusOK, "Silence alert updated", s.silenceAlertView(app, rule, now))
}
