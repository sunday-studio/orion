package api

import (
	"errors"
	"net/http"
	"orion/core/internal/db"
	"orion/core/internal/logstore"
	"orion/core/internal/service"
	"orion/core/internal/utils"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func toLogAlertRule(r db.LogAlertRule) LogAlertRule {
	return LogAlertRule{ID: r.ID, Name: r.Name, AppID: r.AppID, Mode: r.Mode, Severity: r.Severity, Event: r.Event, Q: r.Text, Threshold: r.Threshold,
		WindowSeconds: r.WindowSeconds, Enabled: r.Enabled, State: r.State, LastCount: r.LastCount, LastEvaluatedAt: r.LastEvaluatedAt, CreatedAt: r.CreatedAt}
}

func validateLogAlertRule(r db.LogAlertRule) error {
	switch {
	case strings.TrimSpace(r.Name) == "" || len(r.Name) > 80:
		return errors.New("name is required (at most 80 characters)")
	case r.Mode != service.LogAlertModeThreshold && r.Mode != service.LogAlertModeAbsence && r.Mode != service.LogAlertModeSilence:
		return errors.New("mode must be threshold, absence or silence")
	case r.Mode == service.LogAlertModeSilence && (r.WindowSeconds < service.LogSilenceMinSeconds || r.WindowSeconds > service.LogSilenceMaxSeconds):
		return errors.New("window_seconds must be between 300 and 604800 for silence rules")
	case r.Mode == service.LogAlertModeSilence && (r.Severity != "" || r.Event != "" || r.Text != ""):
		return errors.New("silence rules watch every log; severity, event and q are not allowed")
	case r.Mode != service.LogAlertModeSilence && (r.WindowSeconds < 60 || r.WindowSeconds > 86400):
		return errors.New("window_seconds must be between 60 and 86400")
	case r.Threshold < 0 || r.Threshold > 1_000_000:
		return errors.New("threshold must be between 0 and 1000000")
	case len(r.Severity) > 40 || len(r.Event) > 200 || len(r.Text) > 200:
		return errors.New("severity, event and q are limited in length")
	}
	if r.Severity != "" {
		for _, name := range splitList(strings.TrimPrefix(r.Severity, ">=")) {
			if _, ok := logstore.CanonicalSeverity(name); !ok {
				return errors.New("severity contains an unknown level: " + name)
			}
		}
	}
	return nil
}

func (s *Server) logAlertService() *service.LogAlertService {
	var store *logstore.Store
	if s.logs != nil {
		store = s.logs.store
	}
	return service.NewLogAlertService(s.db, s.logger, s.cfg, store)
}

func (s *Server) listLogAlertRulesImpl(c *gin.Context) {
	var rows []db.LogAlertRule
	if err := s.db.Order("created_at DESC").Find(&rows).Error; err != nil {
		utils.InternalError(c, "Failed to list log alert rules", err)
		return
	}
	out := make([]LogAlertRule, 0, len(rows))
	for _, r := range rows {
		out = append(out, toLogAlertRule(r))
	}
	utils.SuccessResponse(c, http.StatusOK, "Log alert rules retrieved successfully", gin.H{"rules": out})
}

func (s *Server) createLogAlertRuleImpl(c *gin.Context) {
	var req LogAlertRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.BadRequest(c, "name and app_id are required")
		return
	}
	var app db.App
	if err := s.db.Select("id").Where("id = ?", req.AppID).First(&app).Error; err != nil {
		utils.BadRequest(c, "app_id does not match an app")
		return
	}
	now := time.Now().UTC()
	rule := db.LogAlertRule{ID: utils.GenerateID("log_alert"), Name: strings.TrimSpace(req.Name), AppID: req.AppID, Mode: service.LogAlertModeThreshold,
		Severity: strings.TrimSpace(req.Severity), Event: strings.TrimSpace(req.Event), Text: strings.TrimSpace(req.Q), Threshold: 0, WindowSeconds: 300, Enabled: true, State: "ok", CreatedAt: now, UpdatedAt: now}
	if req.Mode != "" {
		rule.Mode = req.Mode
	}
	if req.Threshold != nil {
		rule.Threshold = *req.Threshold
	}
	if req.WindowSeconds != nil {
		rule.WindowSeconds = *req.WindowSeconds
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if err := validateLogAlertRule(rule); err != nil {
		utils.BadRequest(c, err.Error())
		return
	}
	if rule.Mode == service.LogAlertModeSilence {
		if existing, err := s.loadSilenceRule(rule.AppID); err != nil {
			utils.InternalError(c, "Failed to create the rule", err)
			return
		} else if existing != nil {
			utils.BadRequest(c, "this app already has a silence rule; change it with PUT /v1/apps/{id}/silence-alert")
			return
		}
	}
	if err := s.db.Create(&rule).Error; err != nil {
		utils.InternalError(c, "Failed to create the rule", err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, "Log alert rule created", gin.H{"rule": toLogAlertRule(rule)})
}

func (s *Server) loadLogAlertRule(c *gin.Context) (db.LogAlertRule, bool) {
	var rule db.LogAlertRule
	if err := s.db.Where("id = ?", c.Param("id")).First(&rule).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.NotFound(c, "Log alert rule not found")
		} else {
			utils.InternalError(c, "Failed to load the rule", err)
		}
		return db.LogAlertRule{}, false
	}
	return rule, true
}

func (s *Server) updateLogAlertRuleImpl(c *gin.Context) {
	rule, ok := s.loadLogAlertRule(c)
	if !ok {
		return
	}
	var req LogAlertRuleUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.BadRequest(c, "Invalid request payload")
		return
	}
	wasEnabled := rule.Enabled
	// Silence rules are managed only through PUT /v1/apps/{id}/silence-alert, which keeps their
	// invariants (one per app, grace after enabling, incident retirement).
	if rule.Mode == service.LogAlertModeSilence || req.Mode == service.LogAlertModeSilence {
		utils.BadRequest(c, "silence rules are managed with PUT /v1/apps/{id}/silence-alert; they cannot be edited or converted here")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		rule.Name = strings.TrimSpace(req.Name)
	}
	if req.Mode != "" {
		rule.Mode = req.Mode
	}
	if req.Severity != nil {
		rule.Severity = strings.TrimSpace(*req.Severity)
	}
	if req.Event != nil {
		rule.Event = strings.TrimSpace(*req.Event)
	}
	if req.Q != nil {
		rule.Text = strings.TrimSpace(*req.Q)
	}
	if req.Threshold != nil {
		rule.Threshold = *req.Threshold
	}
	if req.WindowSeconds != nil {
		rule.WindowSeconds = *req.WindowSeconds
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if err := validateLogAlertRule(rule); err != nil {
		utils.BadRequest(c, err.Error())
		return
	}
	if wasEnabled && !rule.Enabled {
		if err := s.logAlertService().Retire(&rule, time.Now().UTC()); err != nil {
			utils.InternalError(c, "Failed to resolve the rule's incident", err)
			return
		}
		rule.State = "ok"
	}
	rule.UpdatedAt = time.Now().UTC()
	if err := s.db.Save(&rule).Error; err != nil {
		utils.InternalError(c, "Failed to update the rule", err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, "Log alert rule updated", gin.H{"rule": toLogAlertRule(rule)})
}

func (s *Server) deleteLogAlertRuleImpl(c *gin.Context) {
	rule, ok := s.loadLogAlertRule(c)
	if !ok {
		return
	}
	if err := s.logAlertService().Retire(&rule, time.Now().UTC()); err != nil {
		utils.InternalError(c, "Failed to resolve the rule's incident", err)
		return
	}
	if err := s.db.Delete(&db.LogAlertRule{}, "id = ?", rule.ID).Error; err != nil {
		utils.InternalError(c, "Failed to delete the rule", err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, "Log alert rule deleted", nil)
}

// incidentLogsWindow is 15 minutes before the incident opened to 5 minutes after it resolved (or now).
// preIncidentOnly stops at the moment it opened, because the cause usually sits before the first failed check.
func incidentLogsWindow(incident db.Incident, preIncidentOnly bool) (from, to time.Time) {
	from = incident.OpenedAt.Add(-15 * time.Minute)
	switch {
	case preIncidentOnly:
		to = incident.OpenedAt
	case incident.ResolvedAt != nil:
		to = incident.ResolvedAt.Add(5 * time.Minute)
	default:
		to = time.Now().UTC()
	}
	return from, to
}

func (s *Server) getIncidentLogsImpl(c *gin.Context) {
	var incident db.Incident
	if err := s.db.Where("id = ?", c.Param("id")).First(&incident).Error; err != nil {
		utils.NotFound(c, "Incident not found")
		return
	}
	limit := min(utils.QueryInt(c, "limit", 100), logstore.MaxPageSize)
	preIncidentOnly := false
	if raw := strings.TrimSpace(c.Query("pre_incident_only")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			utils.BadRequest(c, "pre_incident_only must be true or false")
			return
		}
		preIncidentOnly = parsed
	}
	from, to := incidentLogsWindow(incident, preIncidentOnly)

	// An explicit app_id wins; otherwise the incident's monitor decides, through its service and
	// then through the log alert rule that owns it.
	out := IncidentLogsResponse{Entries: []LogEntry{}, Source: service.IncidentLogsViaNone, AppIDs: []string{}, PreIncidentOnly: preIncidentOnly, From: from, To: to}
	src, err := s.serviceCatalog().IncidentLogSource(incident.MonitorID)
	if err != nil {
		utils.InternalError(c, "Failed to resolve the incident's app logs", err)
		return
	}
	out.ServiceID, out.ServiceName = src.ServiceID, src.ServiceName
	if appID := strings.TrimSpace(c.Query("app_id")); appID != "" {
		out.Source, out.AppIDs = "query", []string{appID}
	} else {
		out.Source = src.Via
		if len(src.AppIDs) > 0 {
			out.AppIDs = src.AppIDs
		}
	}

	var entries []LogEntry
	if len(out.AppIDs) > 0 && s.logs != nil {
		rows, _, err := s.logs.store.List(logstore.Query{AppIDs: out.AppIDs, From: from, To: to, Limit: limit})
		if err != nil {
			utils.InternalError(c, "Failed to load app logs", err)
			return
		}
		names := s.appNames(out.AppIDs)
		for _, r := range rows {
			entries = append(entries, toLogEntry(r, names))
		}
	}
	var node db.Node
	if err := s.db.Select("id", "machine_id").Where("id = ?", incident.NodeID).First(&node).Error; err == nil && node.MachineId != "core" && node.MachineId != "" {
		var rows []db.ServiceLogEntry
		if err := s.db.Where("node_id = ? AND occurred_at BETWEEN ? AND ?", node.ID, from, to).Order("occurred_at DESC").Limit(limit).Find(&rows).Error; err == nil {
			entries = append(entries, nodeLogEntries(rows)...)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Timestamp.After(entries[j].Timestamp) })
	if len(entries) > limit {
		entries = entries[:limit]
	}
	if entries != nil {
		out.Entries = entries
	}
	utils.SuccessResponse(c, http.StatusOK, "Incident logs retrieved successfully", out)
}
