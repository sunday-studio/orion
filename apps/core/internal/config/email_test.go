package config

import (
	"os"
	"testing"
	"time"
)

func TestEmailPrecedenceEnvironmentOverSettingsAndKeyFile(t *testing.T) {
	cfg := &Config{}
	if cfg.Email().Provider != EmailProviderOff {
		t.Fatal("empty config should have mail off")
	}
	cfg.SetEmailOverride(EmailOverride{ResendAPIKey: "re_saved", From: "saved@example.com", ReplyTo: "r@example.com"})
	if e := cfg.Email(); e.Provider != EmailProviderResend || e.KeySource != "settings" || e.FromSource != "settings" || e.FromName != "Orion" {
		t.Fatalf("settings = %+v", e)
	}
	cfg.ResendAPIKey, cfg.EmailFrom = " re_env ", "env@example.com"
	if e := cfg.Email(); e.APIKey != "re_env" || e.KeySource != "environment" || e.From != "env@example.com" || e.FromSource != "environment" {
		t.Fatalf("env = %+v", e)
	}
	addr, err := cfg.Email().FromAddress()
	if err != nil || addr.String() != `"Orion" <env@example.com>` {
		t.Fatalf("from = %v %v", addr, err)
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
