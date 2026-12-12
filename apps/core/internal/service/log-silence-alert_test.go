package service

import (
	"orion/core/internal/db"
	"testing"
	"time"
)

func (f *logAlertFixture) setLastIngest(at *time.Time) {
	f.database.Model(&db.App{}).Where("id = ?", f.app.ID).Update("last_ingest_at", at)
}

func TestLogSilenceFiresAfterThresholdAndRecoversOnNextLog(t *testing.T) {
	f := newLogAlertFixture(t)
	rule := f.rule(t, db.LogAlertRule{Name: "No logs from checkout", Mode: LogAlertModeSilence, WindowSeconds: 3600})
	last := f.now.Add(-30 * time.Minute)
	f.setLastIngest(&last)

	if changed, err := f.svc.Evaluate(rule, f.now); err != nil || changed || rule.State != "ok" {
		t.Fatalf("recent log: changed %v state %s err %v, want ok", changed, rule.State, err)
	}
	later := f.now.Add(45 * time.Minute) // 75 minutes since the last log
	if changed, err := f.svc.Evaluate(rule, later); err != nil || !changed || rule.State != "firing" {
		t.Fatalf("silent past threshold: changed %v state %s err %v, want firing", changed, rule.State, err)
	}
	if got := f.incidentsFor(rule); len(got) != 1 || got[0].Status != "open" {
		t.Fatalf("incidents = %+v, want one open", got)
	}
	// Still silent: no second incident.
	if _, err := f.svc.Evaluate(rule, later.Add(time.Minute)); err != nil || len(f.incidentsFor(rule)) != 1 {
		t.Fatalf("repeat evaluate err %v incidents %d, want one", err, len(f.incidentsFor(rule)))
	}
	resumed := later.Add(2 * time.Minute)
	f.setLastIngest(&resumed)
	if changed, err := f.svc.Evaluate(rule, resumed.Add(time.Second)); err != nil || !changed || rule.State != "ok" {
		t.Fatalf("logs resumed: changed %v state %s err %v, want ok", changed, rule.State, err)
	}
	if got := f.incidentsFor(rule)[0].Status; got != "resolved" {
		t.Fatalf("incident status = %q, want resolved", got)
	}
}

func TestLogSilenceNeverSentAppFiresOneThresholdAfterCreationNotBefore(t *testing.T) {
	f := newLogAlertFixture(t)
	rule := f.rule(t, db.LogAlertRule{Name: "never", Mode: LogAlertModeSilence, WindowSeconds: 3600, CreatedAt: f.now})
	if _, err := f.svc.Evaluate(rule, f.now.Add(59*time.Minute)); err != nil || rule.State != "ok" {
		t.Fatalf("inside grace: state %s err %v, want ok", rule.State, err)
	}
	if changed, err := f.svc.Evaluate(rule, f.now.Add(61*time.Minute)); err != nil || !changed || rule.State != "firing" {
		t.Fatalf("past grace: changed %v state %s err %v, want firing", changed, rule.State, err)
	}
}

func TestLogSilenceOldLastIngestDoesNotFireBeforeRuleGrace(t *testing.T) {
	// Clearing logs bumps created_at; an old last_ingest_at must not defeat that grace.
	f := newLogAlertFixture(t)
	old := f.now.Add(-48 * time.Hour)
	f.setLastIngest(&old)
	rule := f.rule(t, db.LogAlertRule{Name: "fresh rule", Mode: LogAlertModeSilence, WindowSeconds: 3600, CreatedAt: f.now.Add(-5 * time.Minute)})
	if _, err := f.svc.Evaluate(rule, f.now); err != nil || rule.State != "ok" {
		t.Fatalf("state %s err %v, want ok during grace", rule.State, err)
	}
}

func TestLogSilenceRetireResolvesIncident(t *testing.T) {
	f := newLogAlertFixture(t)
	rule := f.rule(t, db.LogAlertRule{Name: "retire", Mode: LogAlertModeSilence, WindowSeconds: 300, CreatedAt: f.now.Add(-time.Hour)})
	if _, err := f.svc.Evaluate(rule, f.now); err != nil || rule.State != "firing" {
		t.Fatalf("state %s err %v, want firing", rule.State, err)
	}
	if err := f.svc.Retire(rule, f.now); err != nil {
		t.Fatal(err)
	}
	if got := f.incidentsFor(rule)[0].Status; got != "resolved" {
		t.Fatalf("incident status = %q, want resolved", got)
	}
}

func TestLogSilenceEvaluationDoesNotNeedTheLogStore(t *testing.T) {
	f := newLogAlertFixture(t)
	f.svc.logs = nil // a COUNT over the log store would panic
	rule := f.rule(t, db.LogAlertRule{Name: "cheap", Mode: LogAlertModeSilence, WindowSeconds: 300})
	if _, err := f.svc.Evaluate(rule, f.now); err != nil {
		t.Fatal(err)
	}
}

func TestLogSilenceFiringThenClearLogsResolvesOnNextEvaluation(t *testing.T) {
	f := newLogAlertFixture(t)
	rule := f.rule(t, db.LogAlertRule{Name: "cleared", Mode: LogAlertModeSilence, WindowSeconds: 300, CreatedAt: f.now.Add(-time.Hour)})
	if _, err := f.svc.Evaluate(rule, f.now); err != nil || rule.State != "firing" {
		t.Fatalf("state %s err %v, want firing", rule.State, err)
	}
	// Clear-logs: last_ingest_at is nulled and created_at is bumped to now.
	f.setLastIngest(nil)
	f.database.Model(&db.LogAlertRule{}).Where("id = ?", rule.ID).Update("created_at", f.now)
	var live db.LogAlertRule
	f.database.First(&live, "id = ?", rule.ID)
	if changed, err := f.svc.Evaluate(&live, f.now.Add(time.Minute)); err != nil || !changed || live.State != "ok" {
		t.Fatalf("after clear: changed %v state %s err %v, want ok", changed, live.State, err)
	}
	if got := f.incidentsFor(rule)[0].Status; got != "resolved" {
		t.Fatalf("incident status = %q, want resolved", got)
	}
}
