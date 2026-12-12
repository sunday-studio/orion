package service

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"orion/core/internal/db"
)

func TestZeroSizeFilesystemIsUnknownNotCritical(t *testing.T) {
	svc, hook := storageFixture(t, DiskUsage{Path: "/data"})
	if err := svc.checkStorage(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var monitors, incidents int64
	svc.db.Model(&db.Monitor{}).Where("id = ?", coreStorageMonitorID).Count(&monitors)
	svc.db.Model(&db.Incident{}).Count(&incidents)
	if monitors != 0 || incidents != 0 || hook.Calls() != 0 {
		t.Fatalf("zero-size fs: monitors=%d incidents=%d calls=%d, want none", monitors, incidents, hook.Calls())
	}
	if !svc.storageZeroWarned {
		t.Fatal("expected the one-time warning flag to be set")
	}
}

func TestDirectAlertQuotaCapsRepeatsAndResetsOnRecovery(t *testing.T) {
	svc, hook, _ := selfMonitorFixture(t)
	svc.cfg.AlertMaxRepeats, svc.cfg.AlertRepeatInterval = 3, 6*time.Hour
	now := time.Now().UTC()
	send := func(at time.Time) { svc.notifyDirect("core-storage", "t", "x", at) }

	send(now)
	send(now.Add(time.Hour)) // inside the 6h cooldown
	if hook.Calls() != 1 {
		t.Fatalf("cooldown: calls=%d, want 1", hook.Calls())
	}
	send(now.Add(7 * time.Hour))
	send(now.Add(14 * time.Hour))
	send(now.Add(30 * time.Hour)) // over the cap of 3
	send(now.Add(60 * time.Hour))
	if hook.Calls() != 3 {
		t.Fatalf("cap: calls=%d, want 3", hook.Calls())
	}
	svc.resetDirect("core-storage")
	send(now.Add(61 * time.Hour))
	if hook.Calls() != 4 {
		t.Fatalf("after recovery: calls=%d, want 4", hook.Calls())
	}
}

func TestDiskRecoveryHasHysteresis(t *testing.T) {
	svc, _ := storageFixture(t, diskOf(100, 85)) // warn at 80
	now := time.Now().UTC()
	level := func(usedGB uint64) DiskLevel {
		svc.readDisk = func(string) (DiskUsage, error) { return diskOf(100, usedGB), nil }
		if err := svc.checkStorage(now); err != nil {
			t.Fatal(err)
		}
		return svc.diskLevel
	}
	if got := level(85); got != DiskLevelWarn {
		t.Fatalf("85%%: %s", got)
	}
	if got := level(78); got != DiskLevelWarn {
		t.Fatalf("78%% should stay warn (needs < 75%%): %s", got)
	}
	if got := level(74); got != DiskLevelOK {
		t.Fatalf("74%% should recover: %s", got)
	}
	if got := level(78); got != DiskLevelOK {
		t.Fatalf("78%% after recovery stays ok: %s", got)
	}
}

func TestDeletedStorageAndWorkerMonitorsStayRemoved(t *testing.T) {
	svc, hook := storageFixture(t, diskOf(10, 10))
	now := time.Now().UTC()
	recordWorkerHeartbeat(t, svc.db, now.Add(-time.Second))
	if err := svc.Check(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	later := now.Add(5 * time.Minute)
	if err := svc.Check(t.Context(), later); err != nil { // worker stale, disk critical
		t.Fatal(err)
	}
	var open int64
	svc.db.Model(&db.Incident{}).Where("status = ?", "open").Count(&open)
	if open != 2 {
		t.Fatalf("open incidents = %d, want 2", open)
	}
	mgmt := NewCoreMonitorManagementService(svc.db, svc.logger, svc.cfg)
	for _, id := range []string{coreWorkerMonitorID, coreStorageMonitorID} {
		if err := mgmt.DeleteMonitor(id, true); err != nil {
			t.Fatalf("delete %s: %v", id, err)
		}
	}
	svc.db.Model(&db.Incident{}).Where("status = ?", "open").Count(&open)
	if open != 0 {
		t.Fatalf("open incidents after delete = %d", open)
	}
	calls := hook.Calls()
	if err := svc.Check(t.Context(), later.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var active int64
	svc.db.Model(&db.Monitor{}).Where("id IN ? AND lifecycle = ?", selfMonitorMonitorIDs, "active").Count(&active)
	svc.db.Model(&db.Incident{}).Where("status = ?", "open").Count(&open)
	if active != 0 || open != 0 || hook.Calls() != calls {
		t.Fatalf("recreated: active=%d open=%d extra calls=%d", active, open, hook.Calls()-calls)
	}
}

func TestWorkerNotExpectedOptOut(t *testing.T) {
	svc, _, database := selfMonitorFixture(t)
	now := time.Now().UTC()
	recordWorkerHeartbeat(t, database, now.Add(-time.Second))
	_ = svc.Check(t.Context(), now)
	_ = svc.Check(t.Context(), now.Add(5*time.Minute))
	var open int64
	database.Model(&db.Incident{}).Where("monitor_id = ? AND status = ?", coreWorkerMonitorID, "open").Count(&open)
	if open != 1 {
		t.Fatalf("precondition: open=%d", open)
	}
	svc.cfg.WorkerNotExpected = true
	if err := svc.Check(t.Context(), now.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	database.Model(&db.Incident{}).Where("monitor_id = ? AND status = ?", coreWorkerMonitorID, "open").Count(&open)
	if open != 0 {
		t.Fatalf("opt-out should resolve the incident, open=%d", open)
	}
}

func TestRedactURLErrorStripsTokens(t *testing.T) {
	err := redactURLError(&url.Error{Op: "Post", URL: "https://hooks.example.com/services/T0/B0/SECRET?token=abc", Err: errors.New("dial tcp: refused")})
	msg := err.Error()
	if strings.Contains(msg, "SECRET") || strings.Contains(msg, "abc") || !strings.Contains(msg, "hooks.example.com") {
		t.Fatalf("unredacted: %s", msg)
	}
}

func TestPurgedSelfMonitorsAreNotRecreated(t *testing.T) {
	svc, _ := storageFixture(t, diskOf(10, 10))
	now := time.Now().UTC()
	recordWorkerHeartbeat(t, svc.db, now.Add(-time.Second))
	if err := svc.Check(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	mgmt := NewCoreMonitorManagementService(svc.db, svc.logger, svc.cfg)
	for _, id := range selfMonitorMonitorIDs {
		if err := mgmt.DeleteMonitor(id, true); err != nil {
			t.Fatal(err)
		}
	}
	later := now.AddDate(0, 0, deletedMonitorHistoryDays+10)
	if _, err := PurgeDeletedMonitors(svc.db, svc.logger, later); err != nil {
		t.Fatal(err)
	}
	if err := svc.Check(t.Context(), later); err != nil {
		t.Fatal(err)
	}
	var active, total int64
	svc.db.Model(&db.Monitor{}).Where("id IN ?", selfMonitorMonitorIDs).Count(&total)
	svc.db.Model(&db.Monitor{}).Where("id IN ? AND lifecycle = ?", selfMonitorMonitorIDs, "active").Count(&active)
	if total != 2 || active != 0 {
		t.Fatalf("after purge: rows=%d active=%d, want the 2 tombstones kept and none active", total, active)
	}
}

func TestNoQuotaSpentWithoutWebhookChannel(t *testing.T) {
	svc, hook, database := selfMonitorFixture(t)
	database.Model(&db.AlertChannel{}).Where("1 = 1").Update("enabled", false)
	now := time.Now().UTC()
	svc.notifyDirect("core-storage", "t", "x", now)
	database.Model(&db.AlertChannel{}).Where("1 = 1").Update("enabled", true)
	svc.notifyDirect("core-storage", "t", "x", now.Add(time.Second))
	if hook.Calls() != 1 {
		t.Fatalf("calls=%d, want 1: a send with no channel must not start the cooldown", hook.Calls())
	}
}
