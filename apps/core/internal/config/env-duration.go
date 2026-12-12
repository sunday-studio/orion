package config

import (
	"os"
	"strings"
	"time"
)

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed < 0 {
		return -1 // invalid: left negative so Validate rejects it instead of silently using the default
	}
	return parsed
}
