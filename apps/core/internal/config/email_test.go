package config

import (
	"os"
	"testing"
	"time"
)

func TestEmailPrecedenceSettingsOverEnvironmentOverNone(t *testing.T) {
	cfg := &Config{}
	if cfg.Email().Provider != EmailProviderOff {
		t.Fatal("empty config should have mail off")
	}
	// Environment alone is the default.
	cfg.ResendAPIKey, cfg.EmailFrom, cfg.EmailFromName, cfg.EmailReplyTo = " re_env ", "env@example.com", "Env Name", "env-reply@example.com"
	e := cfg.Email()
	if e.APIKey != "re_env" || e.KeySource != "env" || e.From != "env@example.com" || e.FromSource != "env" || e.FromName != "Env Name" || e.FromNameSource != "env" || e.ReplyTo != "env-reply@example.com" || e.ReplyToSource != "env" {
		t.Fatalf("env = %+v", e)
	}
	// Saved values override per field; the rest keeps falling back to the environment.
	cfg.SetEmailOverride(EmailOverride{ResendAPIKey: "re_saved", From: "saved@example.com"})
	e = cfg.Email()
	if e.APIKey != "re_saved" || e.KeySource != "settings" || e.From != "saved@example.com" || e.FromSource != "settings" || e.FromName != "Env Name" || e.ReplyToSource != "env" {
		t.Fatalf("settings over env = %+v", e)
	}
	addr, err := e.FromAddress()
	if err != nil || addr.String() != `"Env Name" <saved@example.com>` {
		t.Fatalf("from = %v %v", addr, err)
	}
	// Clearing Settings falls back to the environment again.
	cfg.SetEmailOverride(EmailOverride{})
	if e = cfg.Email(); e.APIKey != "re_env" || e.KeySource != "env" || e.From != "env@example.com" {
		t.Fatalf("cleared = %+v", e)
	}
	// Settings alone, with no environment, and the built-in sender name.
	bare := &Config{}
	bare.SetEmailOverride(EmailOverride{ResendAPIKey: "re_saved", From: "s@example.com"})
	if e = bare.Email(); e.KeySource != "settings" || e.FromName != "Orion" || e.FromNameSource != EmailSourceNone || e.ReplyToSource != EmailSourceNone {
		t.Fatalf("settings only = %+v", e)
	}
}

func TestResendKeyLoadsFromFileAndEnvironment(t *testing.T) {
	path := t.TempDir() + "/key"
	if err := os.WriteFile(path, []byte("re_from_file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORION_RESEND_API_KEY_FILE", path)
	t.Setenv("ORION_EMAIL_FROM", "Acme <a@example.com>")
	t.Setenv("ORION_EMAIL_FROM_NAME", "Acme Alerts")
	cfg := Load()
	if cfg.ResendAPIKey != "re_from_file" || cfg.Email().Provider != EmailProviderResend || cfg.EmailFromName != "Acme Alerts" {
		t.Fatalf("loaded = %+v", cfg.Email())
	}
}

func TestStatusMailValidationWithResend(t *testing.T) {
	base := Config{CoreWorkerHeartbeatSeconds: 15, CoreWorkerStaleSeconds: 60, DataLifecycleSchedulerSeconds: 3600, AlertMaxRepeats: 3, AlertRepeatInterval: time.Hour, PublicStatusMailEnabled: true,
		PublicStatusURLOrigin: "https://status.example.com", PublicStatusSubscriberSecret: "s"}
	resend := base
	resend.ResendAPIKey, resend.EmailFrom = "re_x", "a@example.com"
	if err := resend.Validate(); err != nil {
		t.Fatalf("Resend key without SMTP: %v", err)
	}
	settingsOnly := base // key saved in Settings: no SMTP variables at all
	if err := settingsOnly.Validate(); err != nil {
		t.Fatalf("no SMTP variables: %v", err)
	}
	bad := resend
	bad.EmailFrom = "nope"
	if err := bad.Validate(); err == nil {
		t.Fatal("invalid ORION_EMAIL_FROM accepted")
	}
	noOrigin := resend
	noOrigin.PublicStatusURLOrigin = ""
	if err := noOrigin.Validate(); err == nil {
		t.Fatal("status mail still needs the origin")
	}
	halfSMTP := base
	halfSMTP.PublicStatusMailFromEmail = "a@example.com"
	if err := halfSMTP.Validate(); err == nil {
		t.Fatal("partial SMTP config should still be rejected")
	}
}
