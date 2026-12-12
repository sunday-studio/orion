package service

import (
	"orion/core/internal/db"
	"orion/core/internal/utils"
	"sort"
	"time"

	"gorm.io/gorm"
)

const (
	overviewServiceLimit  = 8
	overviewHistoryDays   = 90
	overviewRecentLimit   = 5
	overviewOngoingLimit  = 10
	overviewUptimeDays    = 30
	reportingGraceSeconds = 180
)

// Overview is the data behind the Console home screen.
type Overview struct {
	GeneratedAt          time.Time
	State                string // empty | ok | issues
	OngoingIncidentCount int
	HealthIssueCount     int
	FirstRun             OverviewFirstRun
	// NoAlertChannel is true when monitors are set to send alerts but no alert channel is enabled, so those alerts go nowhere.
	NoAlertChannel bool
	NeedsYou       *OverviewIncident
	Ongoing        []OverviewIncident
	Recent         []OverviewIncident
	Stats          OverviewStats
	Services       []OverviewService
}

type OverviewFirstRun struct{ HasServers, HasMonitors, HasApps, HasAlertChannels bool }

type OverviewIncident struct {
	ID, Title, Severity, Status, Summary string
	Number                               int
	OpenedAt                             time.Time
	ResolvedAt                           *time.Time
	NotifiedAt                           *time.Time
	AcknowledgedAt                       *time.Time
	DurationSeconds                      int64
}

type OverviewStats struct {
	MonitorsUp, MonitorsTotal, ServersReporting, ServersTotal int
	Uptime30dPercent                                          *float64
}

type OverviewService struct {
	Name          string
	NodeID        string
	Status        string // up | degraded | down | unknown
	UptimePercent *float64
	Days          []OverviewDay
}

type OverviewDay struct {
	Date   string
	Status string // up | warn | down | none
}

type OverviewBuilder struct {
	db      *gorm.DB
	logger  *utils.Logger
	reports *ReportService
}

func NewOverviewBuilder(database *gorm.DB, logger *utils.Logger, reports *ReportService) *OverviewBuilder {
	return &OverviewBuilder{db: database, logger: logger, reports: reports}
}

var severityRank = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}

func (b *OverviewBuilder) Build(now time.Time) (*Overview, error) {
	o := &Overview{GeneratedAt: now}

	var nodes []db.Node
	if err := b.db.Where("system = ? AND (deleted_at IS NULL OR deleted_at = ?)", false, time.Time{}).Find(&nodes).Error; err != nil {
		return nil, err
	}
	var monitors []db.Monitor
	if err := b.db.Where("lifecycle = ?", "active").Find(&monitors).Error; err != nil {
		return nil, err
	}
	var apps, channels int64
	b.db.Model(&db.App{}).Count(&apps)
	b.db.Model(&db.AlertChannel{}).Count(&channels)
	userMonitors := 0
	for _, m := range monitors {
		if !m.System {
			userMonitors++
		}
	}
	o.NoAlertChannel = b.alertsHaveNowhereToGo()
	o.FirstRun = OverviewFirstRun{HasServers: len(nodes) > 0, HasMonitors: userMonitors > 0, HasApps: apps > 0, HasAlertChannels: channels > 0}

	// Stats from cached computed health (kept fresh by the Worker), so Overview stays cheap.
	healthByNode := map[string]string{}
	for _, m := range monitors {
		h := m.ComputedHealth
		// Core's own monitors (system) can raise health issues for the header chip, but they
		// are not counted as the user's monitors, so a fresh install still reads as empty.
		if h == "down" || h == "degraded" || h == "stale" {
			o.HealthIssueCount++
		}
		if m.System {
			continue
		}
		o.Stats.MonitorsTotal++
		if h == "up" {
			o.Stats.MonitorsUp++
		}
		healthByNode[m.NodeID] = worseHealth(healthByNode[m.NodeID], h)
	}
	o.Stats.ServersTotal = len(nodes)
	for _, a := range nodes {
		grace := time.Duration(max(a.ReportingIntervalSeconds*3, reportingGraceSeconds)) * time.Second
		if now.Sub(a.LastSeen) <= grace {
			o.Stats.ServersReporting++
		}
	}
	o.Stats.Uptime30dPercent = b.uptime(now)

	var active []db.Incident
	if err := b.db.Where("status <> ?", "resolved").Find(&active).Error; err != nil {
		return nil, err
	}
	sort.Slice(active, func(i, j int) bool {
		ri, rj := severityRank[active[i].Severity], severityRank[active[j].Severity]
		if (active[i].Status == "open") != (active[j].Status == "open") {
			return active[i].Status == "open"
		}
		if ri != rj {
			return ri < rj
		}
		return active[i].OpenedAt.Before(active[j].OpenedAt)
	})
	o.OngoingIncidentCount = len(active)
	for i, inc := range active {
		item := b.incident(inc, now)
		if i == 0 && inc.Status == "open" {
			c := item
			b.fillSteps(&c, inc.ID)
			o.NeedsYou = &c
		}
		if i < overviewOngoingLimit {
			o.Ongoing = append(o.Ongoing, item)
		}
	}
	var resolved []db.Incident
	if err := b.db.Where("status = ?", "resolved").Order("resolved_at DESC").Limit(overviewRecentLimit).Find(&resolved).Error; err != nil {
		return nil, err
	}
	for _, inc := range resolved {
		o.Recent = append(o.Recent, b.incident(inc, now))
	}

	switch {
	case !o.FirstRun.HasServers && !o.FirstRun.HasMonitors && o.OngoingIncidentCount == 0 && o.HealthIssueCount == 0:
		o.State = "empty"
	case o.OngoingIncidentCount > 0 || o.HealthIssueCount > 0:
		o.State = "issues"
	default:
		o.State = "ok"
	}
	o.Services = b.services(nodes, healthByNode, now)
	return o, nil
}

func worseHealth(a, b string) string {
	rank := map[string]int{"": 0, "up": 1, "unknown": 2, "stale": 3, "degraded": 4, "down": 5}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

func (b *OverviewBuilder) incident(inc db.Incident, now time.Time) OverviewIncident {
	end := now
	if inc.ResolvedAt != nil {
		end = *inc.ResolvedAt
	}
	return OverviewIncident{ID: inc.ID, Number: inc.Number, Title: inc.Title, Severity: inc.Severity, Status: inc.Status, Summary: inc.LatestEvent,
		OpenedAt: inc.OpenedAt, ResolvedAt: inc.ResolvedAt, DurationSeconds: int64(end.Sub(inc.OpenedAt).Seconds())}
}

// fillSteps adds the Detected / Notified / Acknowledge milestones for the "Needs you now" card.
func (b *OverviewBuilder) fillSteps(item *OverviewIncident, incidentID string) {
	var delivery db.AlertDelivery
	if err := b.db.Where("incident_id = ? AND status = ?", incidentID, "sent").Order("created_at ASC").Limit(1).Find(&delivery).Error; err == nil && delivery.ID != "" {
		t := delivery.CreatedAt
		if delivery.LastAttemptAt != nil {
			t = *delivery.LastAttemptAt
		}
		item.NotifiedAt = &t
	}
	var ack db.IncidentEvent
	if err := b.db.Where("incident_id = ? AND type = ?", incidentID, "incident_acknowledged").Order("created_at ASC").Limit(1).Find(&ack).Error; err == nil && ack.ID != "" {
		t := ack.CreatedAt
		item.AcknowledgedAt = &t
	}
}

func (b *OverviewBuilder) uptime(now time.Time) *float64 {
	since := now.AddDate(0, 0, -overviewUptimeDays).Format("2006-01-02")
	var row struct{ Up, Total int64 }
	if err := b.db.Model(&db.MonitorUptimeRollup{}).Select("COALESCE(SUM(up_count),0) AS up, COALESCE(SUM(total_count),0) AS total").Where("date >= ?", since).Scan(&row).Error; err != nil || row.Total == 0 {
		return nil
	}
	v := 100 * float64(row.Up) / float64(row.Total)
	return &v
}

// services builds the 90-day strip per server, worst first, capped for payload size.
func (b *OverviewBuilder) services(nodes []db.Node, health map[string]string, now time.Time) []OverviewService {
	rank := map[string]int{"down": 0, "degraded": 1, "stale": 2, "unknown": 3, "up": 4, "": 5}
	sort.SliceStable(nodes, func(i, j int) bool {
		return rank[health[nodes[i].ID]] < rank[health[nodes[j].ID]]
	})
	var out []OverviewService
	for _, a := range nodes {
		if len(out) >= overviewServiceLimit {
			break
		}
		res, err := b.reports.getNodeUptime(a.ID, "90d", now)
		if err != nil {
			continue
		}
		svc := OverviewService{Name: a.Name, NodeID: a.ID, Status: overviewStatus(health[a.ID])}
		if res.TotalCount > 0 {
			p := res.UptimePercent
			svc.UptimePercent = &p
		}
		for _, d := range res.DailyBuckets {
			status := "none"
			switch {
			case d.Total == 0:
			case d.UptimePercent >= 99.9:
				status = "up"
			case d.UptimePercent >= 95:
				status = "warn"
			default:
				status = "down"
			}
			svc.Days = append(svc.Days, OverviewDay{Date: d.Date, Status: status})
		}
		out = append(out, svc)
	}
	return out
}

func overviewStatus(h string) string {
	switch h {
	case "up", "down", "degraded":
		return h
	case "stale":
		return "degraded"
	default:
		return "unknown"
	}
}

// alertsHaveNowhereToGo reports whether some monitor sends alerts while no alert channel is enabled.
func (b *OverviewBuilder) alertsHaveNowhereToGo() bool {
	var enabled int64
	b.db.Model(&db.AlertChannel{}).Where("enabled = ?", true).Count(&enabled)
	if enabled > 0 {
		return false
	}
	// Only live servers and unpaused monitors count: a revoked or removed server never alerts.
	var alerting int64
	b.db.Model(&db.NodeMonitorDefinition{}).
		Joins("JOIN nodes ON nodes.id = node_monitor_definitions.node_id").
		Where("node_monitor_definitions.auto_alert = ? AND nodes.token_revoked_at IS NULL AND (nodes.deleted_at IS NULL OR nodes.deleted_at = ? OR nodes.deleted_at < ?)", true, time.Time{}, time.Date(2, 1, 1, 0, 0, 0, 0, time.UTC)).
		Count(&alerting)
	if alerting == 0 {
		b.db.Model(&db.CoreMonitorConfig{}).
			Joins("JOIN monitors ON monitors.id = core_monitor_configs.monitor_id").
			Where("core_monitor_configs.auto_alert = ? AND core_monitor_configs.paused = ? AND monitors.lifecycle = ?", true, false, "active").
			Count(&alerting)
	}
	return alerting > 0
}
