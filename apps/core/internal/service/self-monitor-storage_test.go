package service

import (
	"orion/core/internal/config"
	"orion/core/internal/db"
	"orion/core/internal/testkit"
	"strings"
	"testing"
	"time"
)

const gb = 1024 * bytesPerMB

func diskOf(totalGB, usedGB uint64) DiskUsage {
	total, used := totalGB*gb, usedGB*gb
	return newDiskUsage("/data", total, total-used, total-used)
}

func TestEvaluateDiskLevels(t *testing.T) {
	cfg := &config.Config{DiskWarnPercent: 80, DiskCriticalPercent: 90, DiskMinFreeMB: 500}
	cases := []struct {
		name  string
		usage DiskUsage
		want  DiskLevel
	}{
		{"plenty free", diskOf(10, 5), DiskLevelOK},
		{"warn at 80", diskOf(10, 8), DiskLevelWarn},
		{"critical at 90", diskOf(10, 9), DiskLevelCritical},
		{"full", diskOf(10, 10), DiskLevelCritical},
		// 40% used but only 300 MB free on a 500 MB disk: the floor makes it critical.
		{"small disk under the floor", newDiskUsage("/data", 500*bytesPerMB, 300*bytesPerMB, 300*bytesPerMB), DiskLevelCritical},
	}
	for _, tc := range cases {
		if got := EvaluateDisk(tc.usage, cfg).Level; got != tc.want {
			t.Errorf("%s: level = %s, want %s (used %.1f%%)", tc.name, got, tc.want, tc.usage.UsedPercent)
		}
	}
	if got := EvaluateDisk(diskOf(10, 10), &config.Config{}).Level; got != DiskLevelOK {
		t.Errorf("all thresholds 0 should disable the alert, got %s", got)
	}
}

func TestReadDiskUsageOnRealDirectory(t *testing.T) {
	usage, err := ReadDiskUsage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if usage.TotalBytes == 0 || usage.FreeBytes > usage.TotalBytes || usage.UsedPercent < 0 || usage.UsedPercent > 100 {
		t.Fatalf("implausible usage: %+v", usage)
	}
}

func storageFixture(t *testing.T, usage DiskUsage) (*SelfMonitorService, *testkit.Webhook) {
	t.Helper()
	svc, hook, _ := selfMonitorFixture(t)
	svc.cfg.DataDir = "/data"
	svc.cfg.DiskWarnPercent, svc.cfg.DiskCriticalPercent, svc.cfg.DiskMinFreeMB = 80, 90, 500
	svc.readDisk = func(string) (DiskUsage, error) { return usage, nil }
	return svc, hook
}

func TestCriticalDiskOpensIncidentAndPagesThroughNormalPipeline(t *testing.T) {
	svc, hook := storageFixture(t, diskOf(10, 9))
	if err := svc.checkStorage(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var incidents int64
	svc.db.Model(&db.Incident{}).Where("monitor_id = ? AND status = ?", coreStorageMonitorID, "open").Count(&incidents)
	if incidents != 1 || hook.Calls() != 1 {
		t.Fatalf("open incidents=%d webhook calls=%d, want 1 and 1", incidents, hook.Calls())
	}
	var monitor db.Monitor
	if err := svc.db.First(&monitor, "id = ?", coreStorageMonitorID).Error; err != nil || !monitor.System || monitor.Name != coreStorageMonitorName {
		t.Fatalf("storage monitor = %+v, err %v; want a system monitor named %q", monitor, err, coreStorageMonitorName)
	}
}

func TestHealthyDiskStaysQuietAndWarnOpensDegradedIncident(t *testing.T) {
	svc, hook := storageFixture(t, diskOf(10, 5))
	if err := svc.checkStorage(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var incidents int64
	svc.db.Model(&db.Incident{}).Where("monitor_id = ?", coreStorageMonitorID).Count(&incidents)
	if incidents != 0 || hook.Calls() != 0 {
		t.Fatalf("healthy disk: incidents=%d calls=%d", incidents, hook.Calls())
	}
	svc.readDisk = func(string) (DiskUsage, error) { return diskOf(10, 8), nil }
	if err := svc.checkStorage(time.Now().UTC().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	svc.db.Model(&db.Incident{}).Where("monitor_id = ? AND status = ?", coreStorageMonitorID, "open").Count(&incidents)
	if incidents != 1 {
		t.Fatalf("warn level should open an incident, got %d", incidents)
	}
}

// When the database cannot be written the normal pipeline cannot open an incident or
// queue a delivery. The storage alert must still go out, once per rate-limit window.
func TestStorageAlertIsSentDirectlyWhenReportWritesFail(t *testing.T) {
	svc, hook := storageFixture(t, diskOf(10, 10))
	if err := svc.db.Migrator().DropTable(&db.MonitorReport{}); err != nil { // stand-in for "database or disk is full"
		t.Fatal(err)
	}
	svc.cfg.AlertRepeatInterval = 15 * time.Minute
	now := time.Now().UTC()
	if err := svc.checkStorage(now); err == nil {
		t.Fatal("checkStorage should surface the failed report write")
	}
	if hook.Calls() != 1 {
		t.Fatalf("direct webhook calls = %d, want 1 although the report could not be stored", hook.Calls())
	}
	_ = svc.checkStorage(now.Add(selfMonitorInterval))
	if hook.Calls() != 1 {
		t.Fatalf("direct page repeated inside the rate limit window: %d calls", hook.Calls())
	}
	_ = svc.checkStorage(now.Add(svc.cfg.AlertRepeatInterval + time.Second))
	if hook.Calls() != 2 {
		t.Fatalf("direct page should repeat after the window, calls = %d", hook.Calls())
	}
}

func TestDirectNotificationBodyNamesTheProblem(t *testing.T) {
	svc, hook, _ := selfMonitorFixture(t)
	n, err := svc.alerts.SendDirectNotification(DirectNotification{Key: "core-storage", Title: "Core storage is critical", Text: "disk full"}, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("sent=%d err=%v", n, err)
	}
	if body := string(hook.Bodies()[0]); !strings.Contains(body, "Core storage is critical") || !strings.Contains(body, "direct-core-storage") {
		t.Fatalf("payload missing title or id: %s", body)
	}
}

// 6: a Worker that registered, died, and was pruned by retention must stay down, not go silent.
func TestPrunedDeadWorkerStillReportsDown(t *testing.T) {
	svc, hook, database := selfMonitorFixture(t)
	now := time.Now().UTC()
	recordWorkerHeartbeat(t, database, now.Add(-time.Second))
	if err := svc.Check(t.Context(), now); err != nil {
		t.Fatal(err)
	}

	// Eight days later retention has deleted the dead Worker's row (default 7 days).
	later := now.Add(8 * 24 * time.Hour)
	if _, err := NewRetentionService(database, svc.logger, t.TempDir()).Run(later); err != nil {
		t.Fatal(err)
	}
	var rows int64
	database.Model(&db.CoreWorkerStatus{}).Count(&rows)
	if rows != 0 {
		t.Fatalf("precondition: retention should have pruned the worker row, %d left", rows)
	}
	if err := svc.Check(t.Context(), later); err != nil {
		t.Fatal(err)
	}
	var incidents int64
	database.Model(&db.Incident{}).Where("monitor_id = ? AND status = ?", coreWorkerMonitorID, "open").Count(&incidents)
	if incidents != 1 || hook.Calls() != 1 {
		t.Fatalf("pruned dead worker: open incidents=%d webhook calls=%d, want 1 and 1", incidents, hook.Calls())
	}
}

// A failing Check is never silent: it is kept in Status() and, after repeated failures, paged directly.
func TestRepeatedCheckFailuresAreSurfacedAndPaged(t *testing.T) {
	svc, hook, database := selfMonitorFixture(t)
	if err := database.Migrator().DropTable(&db.CoreWorkerStatus{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	svc.runCheck(t.Context(), now)
	if st := svc.Status(); st.ConsecutiveFailures != 1 || st.LastError == "" || hook.Calls() != 0 {
		t.Fatalf("after one failure: %+v calls=%d, want 1 failure recorded and no page yet", st, hook.Calls())
	}
	svc.runCheck(t.Context(), now.Add(selfMonitorInterval))
	if st := svc.Status(); st.ConsecutiveFailures != 2 || hook.Calls() != 1 {
		t.Fatalf("after two failures: %+v calls=%d, want a direct page", st, hook.Calls())
	}
	svc.runCheck(t.Context(), now.Add(2*selfMonitorInterval))
	if hook.Calls() != 1 {
		t.Fatalf("page repeated within the rate limit window: %d", hook.Calls())
	}

	if err := database.AutoMigrate(&db.CoreWorkerStatus{}); err != nil {
		t.Fatal(err)
	}
	svc.runCheck(t.Context(), now.Add(3*selfMonitorInterval))
	if st := svc.Status(); st.ConsecutiveFailures != 0 || st.LastError != "" || st.LastSuccessAt == nil {
		t.Fatalf("status should recover after a good check: %+v", st)
	}
}
