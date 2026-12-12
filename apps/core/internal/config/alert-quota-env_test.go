package config

import (
	"testing"
	"time"
)

func TestAlertQuotaEnvParsing(t *testing.T) {
	t.Setenv("ORION_ALERT_REPEAT_INTERVAL", "30m")
	t.Setenv("ORION_ALERT_MAX_REPEATS", "5")
	if got := getEnvDuration("ORION_ALERT_REPEAT_INTERVAL", time.Hour); got != 30*time.Minute {
		t.Fatalf("duration = %v", got)
	}
	t.Setenv("ORION_ALERT_REPEAT_INTERVAL", "soon")
	if got := getEnvDuration("ORION_ALERT_REPEAT_INTERVAL", time.Hour); got >= 0 {
		t.Fatalf("invalid duration must stay negative so Validate rejects it, got %v", got)
	}
	t.Setenv("ORION_ALERT_REPEAT_INTERVAL", "")
	if got := getEnvDuration("ORION_ALERT_REPEAT_INTERVAL", 6*time.Hour); got != 6*time.Hour {
		t.Fatalf("default = %v", got)
	}
}

func TestValidateRejectsInvalidAlertQuota(t *testing.T) {
	base := Config{CoreWorkerHeartbeatSeconds: 15, CoreWorkerStaleSeconds: 60, DataLifecycleSchedulerSeconds: 3600, AlertMaxRepeats: 3, AlertRepeatInterval: time.Hour}
	for name, mutate := range map[string]func(*Config){
		"zero repeats":  func(c *Config) { c.AlertMaxRepeats = 0 },
		"zero interval": func(c *Config) { c.AlertRepeatInterval = 0 },
		"bad interval":  func(c *Config) { c.AlertRepeatInterval = -1 },
	} {
		cfg := base
		mutate(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Fatalf("%s: Validate() = nil, want error", name)
		}
	}
}
