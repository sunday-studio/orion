package service

import (
	"orion/core/internal/config"
	"orion/core/internal/db"
	"orion/core/internal/utils"
	"strconv"
	"testing"
	"time"

	"gorm.io/gorm"
)

// autoFixture sets up one node monitor ("Disk /") backed by a definition with the given switches.
func autoFixture(t *testing.T, failAfter int, autoIncident, autoAlert bool) (*gorm.DB, *ReportService, db.Monitor) {
	t.Helper()
	database := setupAlertServiceDatabase(t)
	created := time.Now().UTC().Add(-time.Hour)
	node := db.Node{ID: "node-1", MachineId: "machine-1", Name: "host-1", OS: "linux", Arch: "amd64", Token: "t", LastSeen: created, DefaultAutoIncident: true, DefaultAutoAlert: true}
	monitor := db.Monitor{ID: "monitor-1", NodeID: node.ID, Name: "Disk /", Type: "disk", Lifecycle: "active", Health: "up", ComputedHealth: "up", IncidentState: "up", ReportingIntervalSeconds: 60, CreatedAt: created}
	if err := database.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&monitor).Error; err != nil {
		t.Fatal(err)
	}
	def := db.NodeMonitorDefinition{ID: "def-1", NodeID: node.ID, Name: "Disk /", CheckType: "disk", Params: "{}", IntervalSeconds: 60, FailAfter: failAfter, CreatedBy: "test", CreatedAt: created}
	if err := database.Create(&def).Error; err != nil {
		t.Fatal(err)
	}
	if err := storeAutoFlags(database, &db.NodeMonitorDefinition{}, "id = ?", def.ID, autoIncident, autoAlert); err != nil {
		t.Fatal(err)
	}
	createTestAlertChannel(t, database, db.AlertChannel{Name: "ops-webhook", Type: "webhook", Enabled: true, WebhookURL: "https://alerts.example.com/hook"})
	return database, NewReportService(database, utils.NewLogger(), &config.Config{NodeFailAfterEnforce: true, AlertRecoveryNotifications: true}), monitor
}

var autoReportCounter int

func sendAutoReport(t *testing.T, reports *ReportService, monitorID, health string) {
	t.Helper()
	autoReportCounter++
	payload := MonitorReportPayload{ReportID: "r-" + strconv.Itoa(autoReportCounter), Timestamp: time.Now().UTC().Add(time.Duration(autoReportCounter) * time.Second).Format(time.RFC3339), Health: health, Metrics: map[string]any{}}
	if _, err := reports.StoreMonitorReport(monitorID, payload); err != nil {
		t.Fatalf("report %s: %v", health, err)
	}
}

func deliveriesFor(database *gorm.DB, incidentID string) []db.AlertDelivery {
	var out []db.AlertDelivery
	database.Where("incident_id = ?", incidentID).Order("created_at ASC").Find(&out)
	return out
}

func TestNodeMonitorFailAfterIsEnforcedAndResetByAnUpReport(t *testing.T) {
	database, reports, monitor := autoFixture(t, 3, true, true)
	sendAutoReport(t, reports, monitor.ID, "down")
	sendAutoReport(t, reports, monitor.ID, "down")
	if got := activeIncidents(t, database, monitor.ID); len(got) != 0 {
		t.Fatalf("incidents after 2 of 3 failures = %d, want 0", len(got))
	}
	sendAutoReport(t, reports, monitor.ID, "up")
	sendAutoReport(t, reports, monitor.ID, "down")
	sendAutoReport(t, reports, monitor.ID, "down")
	if got := activeIncidents(t, database, monitor.ID); len(got) != 0 {
		t.Fatalf("an up report must reset the streak; incidents = %d, want 0", len(got))
	}
	sendAutoReport(t, reports, monitor.ID, "down")
	if got := activeIncidents(t, database, monitor.ID); len(got) != 1 || !got[0].Alerting {
		t.Fatalf("third failure in a row = %+v, want one alerting incident", got)
	}
}

func TestNodeMonitorFailAfterEnforcementCanBeSwitchedOff(t *testing.T) {
	database, _, monitor := autoFixture(t, 3, true, true)
	reports := NewReportService(database, utils.NewLogger(), &config.Config{NodeFailAfterEnforce: false})
	sendAutoReport(t, reports, monitor.ID, "down")
	if got := activeIncidents(t, database, monitor.ID); len(got) != 1 {
		t.Fatalf("with enforcement off the first failure opens an incident; got %d", len(got))
	}
}

func TestAutoIncidentOffKeepsHealthRedButOpensNoIncident(t *testing.T) {
	database, reports, monitor := autoFixture(t, 1, false, false)
	sendAutoReport(t, reports, monitor.ID, "down")
	if got := activeIncidents(t, database, monitor.ID); len(got) != 0 {
		t.Fatalf("incidents = %d, want 0 when auto_incident is off", len(got))
	}
	var m db.Monitor
	database.First(&m, "id = ?", monitor.ID)
	if m.Health != "down" || m.IncidentState != "down" {
		t.Fatalf("monitor health %q state %q, want down/down", m.Health, m.IncidentState)
	}
	var deliveries int64
	database.Model(&db.AlertDelivery{}).Count(&deliveries)
	if deliveries != 0 {
		t.Fatalf("deliveries = %d, want 0", deliveries)
	}
	sendAutoReport(t, reports, monitor.ID, "up")
	database.First(&m, "id = ?", monitor.ID)
	if m.IncidentState != "up" {
		t.Fatalf("state after recovery = %q, want up", m.IncidentState)
	}
}

func TestAutoAlertOffOpensIncidentAndLogsASuppressedDeliveryForOpenAndRecovery(t *testing.T) {
	database, reports, monitor := autoFixture(t, 1, true, false)
	sendAutoReport(t, reports, monitor.ID, "down")
	incidents := activeIncidents(t, database, monitor.ID)
	if len(incidents) != 1 || incidents[0].Alerting {
		t.Fatalf("incidents = %+v, want one non-alerting incident", incidents)
	}
	got := deliveriesFor(database, incidents[0].ID)
	if len(got) != 1 || got[0].Status != "suppressed" || got[0].Error != alertsOffReason || got[0].EventType != "incident_opened" {
		t.Fatalf("deliveries = %+v, want one suppressed incident_opened", got)
	}

	// Turning alerts on mid-incident must not make the recovery message appear: the snapshot decides.
	database.Model(&db.NodeMonitorDefinition{}).Where("id = ?", "def-1").Update("auto_alert", true)
	sendAutoReport(t, reports, monitor.ID, "up")
	got = deliveriesFor(database, incidents[0].ID)
	if len(got) != 2 || got[1].EventType != "incident_resolved" || got[1].Status != "suppressed" {
		t.Fatalf("deliveries after recovery = %+v, want a suppressed incident_resolved", got)
	}
}

func TestBothOnSendsAlertAndRecovery(t *testing.T) {
	database, reports, monitor := autoFixture(t, 1, true, true)
	sendAutoReport(t, reports, monitor.ID, "down")
	incidents := activeIncidents(t, database, monitor.ID)
	if len(incidents) != 1 {
		t.Fatalf("incidents = %d, want 1", len(incidents))
	}
	sendAutoReport(t, reports, monitor.ID, "up")
	got := deliveriesFor(database, incidents[0].ID)
	if len(got) != 2 || got[0].Status != "pending" || got[1].EventType != "incident_resolved" || got[1].Status != "pending" {
		t.Fatalf("deliveries = %+v, want pending open and recovery", got)
	}
}

func TestResolveAutoFlagsRejectsAlertWithoutIncident(t *testing.T) {
	yes, no := true, false
	if _, _, err := resolveAutoFlags(&no, &yes, true, true); err == nil {
		t.Fatal("alert on with incident off must be rejected")
	}
	if _, _, err := resolveAutoFlags(nil, &yes, false, false); err == nil {
		t.Fatal("alert on while the incident stays off must be rejected")
	}
	incident, alert, err := resolveAutoFlags(&no, nil, true, true)
	if err != nil || incident || alert {
		t.Fatalf("turning the incident off = %v %v %v, want it to turn the alert off too", incident, alert, err)
	}
	incident, alert, err = resolveAutoFlags(nil, nil, true, true)
	if err != nil || !incident || !alert {
		t.Fatalf("defaults = %v %v %v, want both on", incident, alert, err)
	}
}

func TestDefaultDiskMonitorIsCreatedOnceAndStaysDeleted(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	svc := NewNodeService(database, utils.NewLogger())
	res, err := svc.RegisterNode(&RegisterRequest{MachineId: "m-1", Name: "host", OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	defs, _ := svc.ListMonitorDefinitions(res.NodeID)
	if len(defs) != 1 || defs[0].Name != "Disk /" || defs[0].CheckType != "disk" || defs[0].ParamsParsed["path"] != "/" || defs[0].ParamsParsed["threshold_percent"] != float64(90) ||
		defs[0].IntervalSeconds != 60 || defs[0].FailAfter != 3 || !defs[0].AutoIncident || !defs[0].AutoAlert {
		t.Fatalf("definitions = %+v, want one default Disk /", defs)
	}
	var node db.Node
	database.First(&node, "id = ?", res.NodeID)
	ensureDefaultDiskMonitor(database, utils.NewLogger(), node)
	if again, _ := svc.ListMonitorDefinitions(res.NodeID); len(again) != 1 {
		t.Fatalf("ensure twice = %d definitions, want 1", len(again))
	}
	if err := svc.DeleteMonitorDefinition(res.NodeID, defs[0].ID); err != nil {
		t.Fatal(err)
	}
	database.First(&node, "id = ?", res.NodeID)
	ensureDefaultDiskMonitor(database, utils.NewLogger(), node)
	if after, _ := svc.ListMonitorDefinitions(res.NodeID); len(after) != 0 {
		t.Fatalf("a deleted default disk monitor came back: %+v", after)
	}
}

func TestDefaultDiskMonitorUsesTheDataVolumeOnMacOS(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	svc := NewNodeService(database, utils.NewLogger())
	res, err := svc.RegisterNode(&RegisterRequest{MachineId: "m-mac", Name: "mac", OS: "darwin", Arch: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	defs, _ := svc.ListMonitorDefinitions(res.NodeID)
	if len(defs) != 1 || defs[0].ParamsParsed["path"] != "/System/Volumes/Data" {
		t.Fatalf("definitions = %+v, want the data volume", defs)
	}
}

func TestNewServerDefaultsAreCopiedOntoNewMonitors(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	svc := NewNodeService(database, utils.NewLogger())
	res, _ := svc.RegisterNode(&RegisterRequest{MachineId: "m-2", Name: "host", OS: "linux", Arch: "amd64"})
	no := false
	if _, err := svc.UpdateNodeDetails(res.NodeID, NodeDetailsInput{DefaultAutoIncident: &no}); err != nil {
		t.Fatal(err)
	}
	def, err := svc.CreateMonitorDefinition(res.NodeID, NodeMonitorDefinitionInput{Name: "mem", CheckType: "memory"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	var stored db.NodeMonitorDefinition
	database.First(&stored, "id = ?", def.ID)
	if stored.AutoIncident || stored.AutoAlert {
		t.Fatalf("new monitor = %+v, want both off from the server default", stored)
	}
	yes := true
	if _, err := svc.UpdateNodeDetails(res.NodeID, NodeDetailsInput{DefaultAutoAlert: &yes}); err == nil {
		t.Fatal("a default alert without a default incident must be rejected")
	}
}

func TestNodeOfflineStillOpensWhenTheOnlyMonitorHasIncidentsOff(t *testing.T) {
	database, _, monitor := autoFixture(t, 1, false, false)
	database.Model(&db.Node{}).Where("id = ?", monitor.NodeID).Update("last_seen", time.Now().UTC().Add(-2*time.Hour))
	svc := NewIncidentService(database, utils.NewLogger(), &config.Config{})
	n, err := svc.SweepSilentNodes(time.Now().UTC())
	if err != nil || n != 1 {
		t.Fatalf("SweepSilentNodes = %d, %v, want the dead server flagged", n, err)
	}
}

func TestNodeOfflineIsLeftToMonitorsThatOpenIncidents(t *testing.T) {
	database, _, monitor := autoFixture(t, 1, true, true)
	database.Model(&db.Node{}).Where("id = ?", monitor.NodeID).Update("last_seen", time.Now().UTC().Add(-2*time.Hour))
	svc := NewIncidentService(database, utils.NewLogger(), &config.Config{})
	if n, err := svc.SweepSilentNodes(time.Now().UTC()); err != nil || n != 0 {
		t.Fatalf("SweepSilentNodes = %d, %v, want 0 while a monitor covers the server", n, err)
	}
}

func TestNoAlertChannelIgnoresRevokedServersAndPausedMonitors(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	builder := NewOverviewBuilder(database, utils.NewLogger(), nil)
	now := time.Now().UTC()
	database.Create(&db.Node{ID: "n1", MachineId: "m1", Name: "h", OS: "linux", Arch: "amd64", Token: "t", TokenRevokedAt: &now, DefaultAutoIncident: true, DefaultAutoAlert: true})
	database.Create(&db.NodeMonitorDefinition{ID: "d1", NodeID: "n1", Name: "Disk /", CheckType: "disk", Params: "{}", IntervalSeconds: 60, FailAfter: 3, CreatedAt: now})
	if builder.alertsHaveNowhereToGo() {
		t.Fatal("a revoked server must not trigger the banner")
	}
	database.Create(&db.Monitor{ID: "mc", NodeID: "n1", Name: "site", Type: "http", Lifecycle: "active", Health: "up"})
	database.Create(&db.CoreMonitorConfig{MonitorID: "mc", Kind: "http", Paused: true, NextRunAt: now})
	if builder.alertsHaveNowhereToGo() {
		t.Fatal("a paused monitor must not trigger the banner")
	}
	database.Model(&db.CoreMonitorConfig{}).Where("monitor_id = ?", "mc").Update("paused", false)
	if !builder.alertsHaveNowhereToGo() {
		t.Fatal("an unpaused alerting monitor with no channel must trigger the banner")
	}
}
