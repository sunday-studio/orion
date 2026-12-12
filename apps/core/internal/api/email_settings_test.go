package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"orion/core/internal/db"
	mailer "orion/core/internal/mail"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

const testResendKey = "re_test_not_a_real_key_1234"

func fakeResend(t *testing.T, status int, body string, got *[]map[string]any) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		payload["_auth"] = r.Header.Get("Authorization")
		*got = append(*got, payload)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	prev := mailer.ResendEndpoint
	mailer.ResendEndpoint = srv.URL
	t.Cleanup(func() { srv.Close(); mailer.ResendEndpoint = prev })
}

func TestEmailSettingsKeyIsEncryptedMaskedAndNeverReturned(t *testing.T) {
	server, jwt := authedServer(t)
	var out struct {
		Data EmailSettings `json:"data"`
	}
	r := bearer(t, server, http.MethodGet, "/v1/settings/email", jwt, nil)
	json.Unmarshal(r.Body.Bytes(), &out)
	if r.Code != 200 || out.Data.Provider != "off" || out.Data.KeyConfigured {
		t.Fatalf("default = %d %+v", r.Code, out.Data)
	}
	for name, body := range map[string]gin.H{"bad key": {"resend_api_key": "sk_nope"}, "bad from": {"from": "not an address"}, "bad reply": {"reply_to": "x"}} {
		if r := bearer(t, server, http.MethodPut, "/v1/settings/email", jwt, body); r.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, r.Code)
		}
	}
	r = bearer(t, server, http.MethodPut, "/v1/settings/email", jwt, gin.H{"resend_api_key": testResendKey, "from": "Orion <alerts@example.com>", "reply_to": "help@example.com"})
	json.Unmarshal(r.Body.Bytes(), &out)
	if r.Code != 200 || out.Data.Provider != "resend" || !out.Data.KeyConfigured || out.Data.KeySource != "settings" || out.Data.KeyMask != "re_****1234" || out.Data.FromDomain != "example.com" {
		t.Fatalf("save = %d %+v", r.Code, out.Data)
	}
	if strings.Contains(r.Body.String(), testResendKey) {
		t.Fatal("PUT response contains the key")
	}
	if get := bearer(t, server, http.MethodGet, "/v1/settings/email", jwt, nil); strings.Contains(get.Body.String(), testResendKey) {
		t.Fatal("GET response contains the key")
	}
	var row db.InstanceSettings
	server.db.Where("id = 1").First(&row)
	if row.EmailResendKeyEnc == "" || strings.Contains(row.EmailResendKeyEnc, testResendKey) || row.EmailSecret == "" {
		t.Fatalf("key not encrypted at rest: %+v", row)
	}
	// A fresh process (the Worker) reads the same key back from SQLite.
	server.applyEmailSettings()
	if got := server.cfg.Email().APIKey; got != testResendKey {
		t.Fatalf("decrypted key mismatch")
	}
	// An empty key removes it.
	r = bearer(t, server, http.MethodPut, "/v1/settings/email", jwt, gin.H{"resend_api_key": ""})
	json.Unmarshal(r.Body.Bytes(), &out)
	if out.Data.KeyConfigured || out.Data.Provider != "off" {
		t.Fatalf("remove = %+v", out.Data)
	}
}

func TestEmailSettingsEnvironmentWinsAndIsReadOnly(t *testing.T) {
	server, jwt := authedServer(t)
	server.cfg.ResendAPIKey, server.cfg.EmailFrom = testResendKey, "Orion <env@example.com>"
	var out struct {
		Data EmailSettings `json:"data"`
	}
	r := bearer(t, server, http.MethodGet, "/v1/settings/email", jwt, nil)
	json.Unmarshal(r.Body.Bytes(), &out)
	if out.Data.KeySource != "environment" || out.Data.FromSource != "environment" || out.Data.Provider != "resend" {
		t.Fatalf("env = %+v", out.Data)
	}
	for _, body := range []gin.H{{"resend_api_key": "re_other_key"}, {"from": "x@example.com"}} {
		if r := bearer(t, server, http.MethodPut, "/v1/settings/email", jwt, body); r.Code != http.StatusBadRequest {
			t.Errorf("%v = %d, want 400 while the environment sets it", body, r.Code)
		}
	}
}

func TestSendTestEmailThroughResend(t *testing.T) {
	server, jwt := authedServer(t)
	var got []map[string]any
	fakeResend(t, 200, `{"id":"msg_42"}`, &got)
	server.cfg.ResendAPIKey, server.cfg.EmailFrom = testResendKey, "Orion <env@example.com>"
	if r := bearer(t, server, http.MethodPost, "/v1/settings/email/test", jwt, gin.H{"to": "not-an-address"}); r.Code != http.StatusBadRequest {
		t.Fatalf("bad to = %d", r.Code)
	}
	r := bearer(t, server, http.MethodPost, "/v1/settings/email/test", jwt, gin.H{"to": "me@example.com"})
	if r.Code != 200 || !strings.Contains(r.Body.String(), "msg_42") || len(got) != 1 {
		t.Fatalf("test email = %d %s", r.Code, r.Body.String())
	}
	if got[0]["_auth"] != "Bearer "+testResendKey || !strings.Contains(got[0]["from"].(string), "Orion") || !strings.Contains(got[0]["from"].(string), "<env@example.com>") || !strings.Contains(got[0]["html"].(string), "Email is working") {
		t.Fatalf("resend payload = %v", got[0])
	}
}

func TestSendTestEmailSurfacesResendError(t *testing.T) {
	server, jwt := authedServer(t)
	var got []map[string]any
	fakeResend(t, 422, `{"message":"The example.com domain is not verified."}`, &got)
	server.cfg.ResendAPIKey, server.cfg.EmailFrom = testResendKey, "alerts@example.com"
	r := bearer(t, server, http.MethodPost, "/v1/settings/email/test", jwt, gin.H{"to": "me@example.com"})
	if r.Code != http.StatusBadGateway || !strings.Contains(r.Body.String(), "domain is not verified") || strings.Contains(r.Body.String(), testResendKey) {
		t.Fatalf("error = %d %s", r.Code, r.Body.String())
	}
	// With no key at all the test explains what to configure.
	server.cfg.ResendAPIKey = ""
	if r := bearer(t, server, http.MethodPost, "/v1/settings/email/test", jwt, gin.H{"to": "me@example.com"}); r.Code != http.StatusBadGateway || !strings.Contains(r.Body.String(), "Resend API key") {
		t.Fatalf("unconfigured = %d %s", r.Code, r.Body.String())
	}
}

func TestStatusPageMailGoesThroughResendWhenKeyIsSet(t *testing.T) {
	server := setupTestServer(t)
	var got []map[string]any
	fakeResend(t, 200, `{"id":"m1"}`, &got)
	server.cfg.ResendAPIKey, server.cfg.EmailFrom = testResendKey, "alerts@example.com"
	server.cfg.PublicStatusMailEnabled = true
	server.cfg.PublicStatusURLOrigin, server.cfg.PublicStatusSubscriberSecret = "https://status.example.com", "subscriber-secret"
	if err := server.ensurePublicStatusMailConfigured(); err != nil {
		t.Fatalf("Resend only, no SMTP host: %v", err)
	}
	page := db.StatusPage{ID: "p1", Slug: "acme", Title: "Acme <Status>"}
	if err := server.sendStatusPageSubscriberConfirmation(page, "sub@example.com", "tok"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0]["from"].(string), "<alerts@example.com>") || !strings.Contains(got[0]["from"].(string), "Acme") {
		t.Fatalf("resend call = %v", got)
	}
	if !strings.Contains(got[0]["html"].(string), "https://status.example.com/status/acme/subscribers/confirm/tok") || strings.Contains(got[0]["html"].(string), "<Status>") {
		t.Fatalf("html = %v", got[0]["html"])
	}
	server.cfg.PublicStatusMailEnabled = false
	if err := server.ensurePublicStatusMailConfigured(); err == nil {
		t.Fatal("status mail should stay off without ORION_PUBLIC_STATUS_MAIL_ENABLED")
	}
}
