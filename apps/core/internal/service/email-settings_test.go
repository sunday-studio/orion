package service

import (
	"strings"
	"testing"

	"orion/core/internal/db"

	"gorm.io/gorm"
)

func TestLoadEmailOverrideReturnsDatabaseErrors(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	if _, err := SaveEmailSettings(database, EmailSettingsUpdate{APIKey: strPtr(testResendKey)}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()
	override, err := LoadEmailOverride(database, nil)
	if err == nil {
		t.Fatal("a database error must be returned so callers keep the previous override")
	}
	if override.ResendAPIKey != "" {
		t.Fatalf("override = %+v", override)
	}
}

func TestLoadEmailOverrideWarnsWithoutSecretsWhenKeyIsUnreadable(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	if _, err := SaveEmailSettings(database, EmailSettingsUpdate{APIKey: strPtr(testResendKey), From: strPtr("Orion <alerts@example.com>")}); err != nil {
		t.Fatal(err)
	}
	database.Model(&db.InstanceSettings{}).Where("id = 1").Update("email_resend_key_enc", "not-a-valid-ciphertext")
	var warnings []string
	override, err := LoadEmailOverride(database, func(msg string) { warnings = append(warnings, msg) })
	if err != nil {
		t.Fatal(err)
	}
	if override.ResendAPIKey != "" || override.From != "Orion <alerts@example.com>" {
		t.Fatalf("override = %+v", override)
	}
	if len(warnings) != 1 || strings.Contains(warnings[0], testResendKey) || strings.Contains(warnings[0], "not-a-valid-ciphertext") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestEnsureEmailSecretIsStableAndReadOnlyOnceSet(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	first, err := ensureEmailSecret(database)
	if err != nil || first == "" {
		t.Fatalf("first = %q, %v", first, err)
	}
	writes := 0
	database.Callback().Update().Register("count-email-secret-writes", func(*gorm.DB) { writes++ })
	database.Callback().Create().Register("count-email-secret-creates", func(*gorm.DB) { writes++ })
	second, err := ensureEmailSecret(database)
	if err != nil || second != first {
		t.Fatalf("second = %q, %v", second, err)
	}
	if writes != 0 {
		t.Fatalf("ensureEmailSecret wrote %d times when the secret already existed", writes)
	}
}

func TestSaveEmailSettingsStoresSenderNameAndClearsWithEmptyValues(t *testing.T) {
	database := setupAlertServiceDatabase(t)
	saved, err := SaveEmailSettings(database, EmailSettingsUpdate{APIKey: strPtr(testResendKey), From: strPtr("a@example.com"), FromName: strPtr(" Acme "), ReplyTo: strPtr("r@example.com")})
	if err != nil || saved.ResendAPIKey != testResendKey || saved.FromName != "Acme" || saved.ReplyTo != "r@example.com" {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	cleared, err := SaveEmailSettings(database, EmailSettingsUpdate{APIKey: strPtr(""), FromName: strPtr("")})
	if err != nil || cleared.ResendAPIKey != "" || cleared.FromName != "" || cleared.From != "a@example.com" {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
}
