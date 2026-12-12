package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"orion/core/internal/config"
	"orion/core/internal/db"
	mailer "orion/core/internal/mail"
	"orion/core/internal/utils"
	"strings"
	"sync"
	"testing"
	"time"
)

const testResendKey = "re_test_not_a_real_key_9999"

type resendCall struct {
	To             string
	Subject        string
	HTML, Text     string
	IdempotencyKey string
	Auth           string
	UnsubHeader    string
}

type fakeResendAPI struct {
	mu     sync.Mutex
	calls  []resendCall
	reject map[string]int
}

func newFakeResend(t *testing.T) *fakeResendAPI {
	t.Helper()
	f := &fakeResendAPI{reject: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			To      []string          `json:"to"`
			Subject string            `json:"subject"`
			HTML    string            `json:"html"`
			Text    string            `json:"text"`
			Headers map[string]string `json:"headers"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		f.mu.Lock()
		defer f.mu.Unlock()
		if status := f.reject[p.To[0]]; status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"slow down"}`))
			return
		}
		f.calls = append(f.calls, resendCall{To: p.To[0], Subject: p.Subject, HTML: p.HTML, Text: p.Text, IdempotencyKey: r.Header.Get("Idempotency-Key"), Auth: r.Header.Get("Authorization"), UnsubHeader: p.Headers["List-Unsubscribe"]})
		_, _ = w.Write([]byte(`{"id":"msg_1"}`))
	}))
	prev := mailer.ResendEndpoint
	mailer.ResendEndpoint = srv.URL
	t.Cleanup(func() { srv.Close(); mailer.ResendEndpoint = prev })
	return f
}

func resendTestSetup(t *testing.T) (*AlertService, *fakeResendAPI, db.AlertChannel) {
	t.Helper()
	f := newFakeResend(t)
	cfg := &config.Config{ResendAPIKey: testResendKey, EmailFrom: "Orion <alerts@example.com>", PublicURL: "https://orion.test", AlertRecoveryNotifications: true}
	cfg.SetEmailOverride(config.EmailOverride{LinkSecret: "generated-secret"}) // no ORION_ALERT_EMAIL_SECRET, no JWT secret
	database := setupAlertServiceDatabase(t)
	createTestIncident(t, database, "incident-1")
	createTestAlertChannel(t, database, db.AlertChannel{Name: "oncall-mail", Type: "email", Enabled: true, EmailSubjectPrefix: "[prod]"})
	var channel db.AlertChannel
	database.Where("name = ?", "oncall-mail").First(&channel)
	return NewAlertService(database, utils.NewLogger(), cfg), f, channel
}

func TestResendIsTheDefaultTransportWithOnlyAKeyAndSender(t *testing.T) {
	s, f, channel := resendTestSetup(t)
	if err := AlertEmailConfigured(s.cfg); err != nil {
		t.Fatalf("Resend key + from should be enough: %v", err)
	}
	if _, err := s.AddRecipient(channel.ID, "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0].Auth != "Bearer "+testResendKey || !strings.Contains(f.calls[0].HTML, "/alerts/email/confirm/") || !strings.Contains(f.calls[0].Text, "/alerts/email/confirm/") {
		t.Fatalf("confirmation = %+v", f.calls)
	}
	s.db.Model(&db.AlertChannelRecipient{}).Where("channel_id = ?", channel.ID).Update("status", "confirmed")
	if err := queueAndDispatch(s, "incident-1", "incident_opened"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("calls = %d, want confirmation + alert", len(f.calls))
	}
	alert := f.calls[1]
	if !strings.HasPrefix(alert.Subject, "[prod] [Orion] ALERT: ") || !strings.Contains(alert.HTML, "<html") || !strings.Contains(alert.Text, "Unsubscribe: https://orion.test/alerts/email/unsubscribe/") ||
		!strings.HasPrefix(alert.UnsubHeader, "<https://orion.test/alerts/email/unsubscribe/") || !strings.Contains(alert.IdempotencyKey, ":") {
		t.Fatalf("alert = %+v", alert)
	}
}

func TestResendRetryDoesNotDuplicateAndKeepsIdempotencyKeysStable(t *testing.T) {
	s, f, channel := resendTestSetup(t)
	for _, a := range []string{"a@example.com", "b@example.com"} {
		if _, err := s.AddRecipient(channel.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	s.db.Model(&db.AlertChannelRecipient{}).Where("channel_id = ?", channel.ID).Update("status", "confirmed")
	before := len(f.calls)
	f.reject["b@example.com"] = http.StatusTooManyRequests
	if err := queueAndDispatch(s, "incident-1", "incident_opened"); err != nil {
		t.Fatal(err)
	}
	var delivery db.AlertDelivery
	s.db.Where("channel = ?", "oncall-mail").First(&delivery)
	if delivery.Status != "failed" || !strings.Contains(delivery.Error, "b@example.com") || strings.Contains(delivery.Error, testResendKey) {
		t.Fatalf("delivery = %s / %s", delivery.Status, delivery.Error)
	}
	s.db.Model(&db.AlertDelivery{}).Where("id = ?", delivery.ID).Update("next_attempt_at", time.Now().UTC().Add(-time.Second))
	f.mu.Lock()
	delete(f.reject, "b@example.com")
	f.mu.Unlock()
	if _, err := s.ProcessDueDeliveries(10); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, c := range f.calls[before:] {
		counts[c.To]++
		if !strings.HasPrefix(c.IdempotencyKey, delivery.ID+":") {
			t.Errorf("idempotency key %q is not deliveryID:recipientID", c.IdempotencyKey)
		}
	}
	if counts["a@example.com"] != 1 || counts["b@example.com"] != 1 {
		t.Fatalf("per-recipient counts = %v", counts)
	}
}

func TestEmailConfiguredMatrix(t *testing.T) {
	smtp := config.Config{AlertSMTPHost: "smtp.example.com", AlertSMTPPort: 587, AlertSMTPFrom: "a@example.com", AlertSMTPTLS: "starttls", PublicURL: "https://o.test", AlertEmailSecret: "k"}
	resend := config.Config{ResendAPIKey: testResendKey, EmailFrom: "a@example.com", PublicURL: "https://o.test", AlertEmailSecret: "k"}
	both := resend
	both.AlertSMTPHost, both.AlertSMTPPort, both.AlertSMTPFrom = "smtp.example.com", 587, "a@example.com"
	noFrom := resend
	noFrom.EmailFrom = ""
	badFrom := resend
	badFrom.EmailFrom = "nope"
	for name, tc := range map[string]struct {
		cfg      config.Config
		provider string
		ok       bool
	}{"smtp only": {smtp, "smtp", true}, "resend only": {resend, "resend", true}, "both prefers resend": {both, "resend", true}, "none": {config.Config{}, "off", false},
		"resend without sender": {noFrom, "resend", false}, "resend bad sender": {badFrom, "resend", false}} {
		cfg := tc.cfg
		if got := cfg.Email().Provider; got != tc.provider {
			t.Errorf("%s: provider = %s, want %s", name, got, tc.provider)
		}
		if err := AlertEmailConfigured(&cfg); (err == nil) != tc.ok {
			t.Errorf("%s: configured err = %v, ok want %v", name, err, tc.ok)
		}
	}
}

func TestSavedEmailKeyIsEncryptedAndSharedWithTheWorker(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	saved, err := SaveEmailSettings(database, EmailSettingsUpdate{APIKey: strPtr(testResendKey), From: strPtr("Orion <alerts@example.com>")})
	if err != nil || saved.ResendAPIKey != testResendKey || saved.LinkSecret == "" {
		t.Fatalf("save = %+v, %v", saved, err)
	}
	var row db.InstanceSettings
	database.Where("id = 1").First(&row)
	if strings.Contains(row.EmailResendKeyEnc, testResendKey) || row.EmailResendKeyEnc == "" {
		t.Fatal("key stored in plaintext")
	}
	again, _ := LoadEmailOverride(database, nil) // the Workers refresh
	if again.ResendAPIKey != testResendKey || again.LinkSecret != saved.LinkSecret {
		t.Fatalf("worker view = %+v", again)
	}
	cfg := &config.Config{}
	cfg.SetEmailOverride(again)
	if e := cfg.Email(); e.Provider != "resend" || e.KeySource != "settings" {
		t.Fatalf("effective = %+v", e)
	}
	if alertEmailSecret(cfg) != saved.LinkSecret {
		t.Fatal("generated secret should sign links when no env secret is set")
	}
	cfg.AlertEmailSecret = "explicit"
	if alertEmailSecret(cfg) != "explicit" {
		t.Fatal("ORION_ALERT_EMAIL_SECRET must win")
	}
	if MaskEmailKey(testResendKey) != "re_****9999" {
		t.Fatalf("mask = %s", MaskEmailKey(testResendKey))
	}
}

func strPtr(s string) *string { return &s }
