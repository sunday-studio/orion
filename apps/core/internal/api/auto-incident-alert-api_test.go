package api

import (
	"net/http"
	"testing"
)

func TestCoreMonitorAutoSwitchesDefaultOnAndRejectAlertWithoutIncident(t *testing.T) {
	server := setupTestServer(t)
	body := func(extra map[string]interface{}) map[string]interface{} {
		m := map[string]interface{}{"name": "Site", "kind": "http", "config": map[string]interface{}{"url": "https://example.com/health"}}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	type monitorResult struct {
		Data struct {
			Monitor struct {
				ID string `json:"id"`
			} `json:"monitor"`
			Config struct {
				AutoIncident bool `json:"auto_incident"`
				AutoAlert    bool `json:"auto_alert"`
			} `json:"config"`
		} `json:"data"`
	}

	var created monitorResult
	resp := performJSONRequest(t, server, http.MethodPost, "/v1/monitors", body(nil), "")
	if resp.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", resp.Code, resp.Body.String())
	}
	decodeResponse(t, resp, &created)
	if !created.Data.Config.AutoIncident || !created.Data.Config.AutoAlert {
		t.Fatalf("defaults = %+v, want both on", created.Data.Config)
	}

	if r := performJSONRequest(t, server, http.MethodPost, "/v1/monitors", body(map[string]interface{}{"name": "Bad", "auto_incident": false, "auto_alert": true}), ""); r.Code != http.StatusBadRequest {
		t.Fatalf("alert without incident = %d, want 400", r.Code)
	}

	var updated monitorResult
	r := performJSONRequest(t, server, http.MethodPatch, "/v1/monitors/"+created.Data.Monitor.ID, map[string]interface{}{"auto_incident": false}, "")
	if r.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", r.Code, r.Body.String())
	}
	decodeResponse(t, r, &updated)
	if updated.Data.Config.AutoIncident || updated.Data.Config.AutoAlert {
		t.Fatalf("after turning the incident off = %+v, want the alert off too", updated.Data.Config)
	}
	if r := performJSONRequest(t, server, http.MethodPatch, "/v1/monitors/"+created.Data.Monitor.ID, map[string]interface{}{"auto_alert": true}, ""); r.Code != http.StatusBadRequest {
		t.Fatalf("alert on while incident off = %d, want 400", r.Code)
	}
}

func TestNodeMonitorDefinitionAutoSwitchesAndOverviewNoChannelFlag(t *testing.T) {
	server := setupTestServer(t)
	node := registerTestNode(t, server)
	base := "/v1/nodes/" + node.Data.NodeID + "/monitor-definitions"
	r := performJSONRequest(t, server, http.MethodPost, base, map[string]interface{}{"name": "mem", "check_type": "memory", "auto_incident": false, "auto_alert": true}, "")
	if r.Code != http.StatusBadRequest {
		t.Fatalf("alert without incident = %d, want 400", r.Code)
	}
	r = performJSONRequest(t, server, http.MethodPost, base, map[string]interface{}{"name": "mem", "check_type": "memory", "auto_incident": true, "auto_alert": false}, "")
	if r.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", r.Code, r.Body.String())
	}
	defs := definitionsOf(t, server, node.Data.NodeID)
	if d := defs["mem"]; !d.AutoIncident || d.AutoAlert {
		t.Fatalf("mem = %+v, want incident on, alert off", d)
	}
	if d := defs["Disk /"]; !d.AutoIncident || !d.AutoAlert {
		t.Fatalf("the default disk monitor = %+v, want both on", d)
	}

	var ov struct{ Data OverviewResponse }
	decodeResponse(t, performJSONRequest(t, server, http.MethodGet, "/v1/overview", nil, ""), &ov)
	if !ov.Data.NoAlertChannel {
		t.Fatal("monitors send alerts and no channel exists: no_alert_channel must be true")
	}
}
