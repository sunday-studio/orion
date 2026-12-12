package api

import (
	"encoding/json"
	"net/http"
	"orion/core/internal/db"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func silenceAlertBody(t *testing.T, body []byte) LogSilenceAlert {
	t.Helper()
	var out struct {
		Data LogSilenceAlert `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

func TestLogSilenceAlertLifecycleAndValidation(t *testing.T) {
	server := setupLogsServer(t, nil)
	appID, _ := createAppWithKey(t, server, "silent-app")
	path := "/v1/apps/" + appID + "/silence-alert"

	off := performJSONRequest(t, server, http.MethodGet, path, nil, "")
	if got := silenceAlertBody(t, off.Body.Bytes()); off.Code != 200 || got.Enabled || got.State != "off" || got.ThresholdSeconds != 3600 || got.SilentForSeconds != nil {
		t.Fatalf("initial = %d %+v", off.Code, got)
	}
	for name, body := range map[string]gin.H{"too short": {"enabled": true, "threshold_seconds": 60}, "too long": {"enabled": true, "threshold_seconds": 8 * 86400}, "no enabled": {"threshold_seconds": 600}} {
		if got := performJSONRequest(t, server, http.MethodPut, path, body, "").Code; got != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, got)
		}
	}
	if got := performJSONRequest(t, server, http.MethodPut, "/v1/apps/nope/silence-alert", gin.H{"enabled": true}, "").Code; got != http.StatusNotFound {
		t.Errorf("unknown app status %d, want 404", got)
	}
	// Disabling a rule that never existed creates nothing.
	performJSONRequest(t, server, http.MethodPut, path, gin.H{"enabled": false}, "")
	var count int64
	server.db.Model(&db.LogAlertRule{}).Count(&count)
	if count != 0 {
		t.Fatalf("rules = %d, want none", count)
	}

	on := performJSONRequest(t, server, http.MethodPut, path, gin.H{"enabled": true, "threshold_seconds": 604800}, "")
	got := silenceAlertBody(t, on.Body.Bytes())
	if on.Code != 200 || !got.Enabled || got.State != "ok" || got.ThresholdSeconds != 604800 || got.RuleID == "" || got.SilentForSeconds == nil {
		t.Fatalf("enable = %d %+v", on.Code, got)
	}
	again := silenceAlertBody(t, performJSONRequest(t, server, http.MethodPut, path, gin.H{"enabled": true, "threshold_seconds": 900}, "").Body.Bytes())
	server.db.Model(&db.LogAlertRule{}).Count(&count)
	if again.RuleID != got.RuleID || again.ThresholdSeconds != 900 || count != 1 {
		t.Fatalf("update reused rule: %+v rules=%d", again, count)
	}
	// A second silence rule for the app is refused on the generic route too.
	if code := performJSONRequest(t, server, http.MethodPost, "/v1/logs/alerts", gin.H{"name": "dup", "app_id": appID, "mode": "silence", "window_seconds": 600}, "").Code; code != http.StatusBadRequest {
		t.Errorf("duplicate silence create status %d, want 400", code)
	}
	if code := performJSONRequest(t, server, http.MethodPost, "/v1/logs/alerts", gin.H{"name": "x", "app_id": appID, "mode": "silence", "window_seconds": 120}, "").Code; code != http.StatusBadRequest {
		t.Errorf("short silence window status %d, want 400", code)
	}

	disabled := silenceAlertBody(t, performJSONRequest(t, server, http.MethodPut, path, gin.H{"enabled": false}, "").Body.Bytes())
	if disabled.Enabled || disabled.State != "off" {
		t.Fatalf("disable = %+v", disabled)
	}
}

func TestPurgeRestartsSilenceGrace(t *testing.T) {
	server := setupLogsServer(t, nil)
	appID, _ := createAppWithKey(t, server, "purged")
	performJSONRequest(t, server, http.MethodPut, "/v1/apps/"+appID+"/silence-alert", gin.H{"enabled": true}, "")
	server.db.Model(&db.LogAlertRule{}).Where("app_id = ?", appID).Update("created_at", time.Now().Add(-48*time.Hour))
	if code := performJSONRequest(t, server, http.MethodPost, "/v1/apps/"+appID+"/purge", nil, "").Code; code != http.StatusOK {
		t.Fatalf("purge status %d", code)
	}
	var rule db.LogAlertRule
	server.db.First(&rule, "app_id = ?", appID)
	if time.Since(rule.CreatedAt) > time.Minute {
		t.Fatalf("created_at = %s, want reset to now", rule.CreatedAt)
	}
}

func TestPatchCannotConvertToOrEditSilenceRules(t *testing.T) {
	server := setupLogsServer(t, nil)
	appID, _ := createAppWithKey(t, server, "patch-silence")
	otherID, _ := createAppWithKey(t, server, "patch-other")
	performJSONRequest(t, server, http.MethodPut, "/v1/apps/"+appID+"/silence-alert", gin.H{"enabled": true}, "")
	var silence db.LogAlertRule
	server.db.First(&silence, "app_id = ? AND mode = ?", appID, "silence")

	// Converting another rule into silence (even for an app that already has one) is refused.
	create := performJSONRequest(t, server, http.MethodPost, "/v1/logs/alerts", gin.H{"name": "t", "app_id": appID}, "")
	var created struct {
		Data struct {
			Rule LogAlertRule `json:"rule"`
		} `json:"data"`
	}
	json.Unmarshal(create.Body.Bytes(), &created)
	for _, body := range []gin.H{{"mode": "silence"}, {"mode": "silence", "window_seconds": 600}} {
		if code := performJSONRequest(t, server, http.MethodPatch, "/v1/logs/alerts/"+created.Data.Rule.ID, body, "").Code; code != http.StatusBadRequest {
			t.Errorf("convert to silence %v status %d, want 400", body, code)
		}
	}
	// A silence rule cannot be converted away, disabled or re-enabled through PATCH.
	for _, body := range []gin.H{{"mode": "threshold"}, {"enabled": false}, {"enabled": true}, {"window_seconds": 600}} {
		if code := performJSONRequest(t, server, http.MethodPatch, "/v1/logs/alerts/"+silence.ID, body, "").Code; code != http.StatusBadRequest {
			t.Errorf("patch silence rule %v status %d, want 400", body, code)
		}
	}
	// Creating silence for another app still works.
	if code := performJSONRequest(t, server, http.MethodPost, "/v1/logs/alerts", gin.H{"name": "s", "app_id": otherID, "mode": "silence", "window_seconds": 600}, "").Code; code != http.StatusCreated {
		t.Errorf("create silence status %d, want 201", code)
	}
	var after db.LogAlertRule
	server.db.First(&after, "id = ?", silence.ID)
	if after.Mode != "silence" || !after.Enabled {
		t.Fatalf("silence rule changed: %+v", after)
	}
}

func TestSilenceReenableRestartsGrace(t *testing.T) {
	server := setupLogsServer(t, nil)
	appID, _ := createAppWithKey(t, server, "reenable")
	path := "/v1/apps/" + appID + "/silence-alert"
	performJSONRequest(t, server, http.MethodPut, path, gin.H{"enabled": true}, "")
	performJSONRequest(t, server, http.MethodPut, path, gin.H{"enabled": false}, "")
	server.db.Model(&db.LogAlertRule{}).Where("app_id = ?", appID).Update("created_at", time.Now().Add(-48*time.Hour))
	performJSONRequest(t, server, http.MethodPut, path, gin.H{"enabled": true}, "")
	var rule db.LogAlertRule
	server.db.First(&rule, "app_id = ?", appID)
	if time.Since(rule.CreatedAt) > time.Minute || rule.State != "ok" {
		t.Fatalf("created_at %s state %s, want reset to now and ok", rule.CreatedAt, rule.State)
	}
}
