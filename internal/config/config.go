package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds application settings.
type Config struct {
	Port             string
	Rooms            []string
	DBPath           string
	MessageRetention time.Duration
}

// Load reads settings from environment variables with sane defaults.
func Load() Config {
	return Config{
		Port:             getEnv("PORT", "8080"),
		Rooms:            []string{"general", "tech", "gaming", "random"},
		DBPath:           getEnv("DB_PATH", "gochat.db"),
		MessageRetention: time.Duration(getEnvInt("RETENTION_DAYS", 30)) * 24 * time.Hour,
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// getEnvInt returns the fallback when the value is missing, invalid or not positive.
func getEnvInt(key string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}