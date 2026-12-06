package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("DB_PATH", "")
	t.Setenv("RETENTION_DAYS", "")

	cfg := Load()

	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want 8080", cfg.Port)
	}
	if cfg.DBPath != "gochat.db" {
		t.Errorf("DBPath = %q, want gochat.db", cfg.DBPath)
	}
	if cfg.MessageRetention != 30*24*time.Hour {
		t.Errorf("MessageRetention = %v, want 30 days", cfg.MessageRetention)
	}
	if len(cfg.Rooms) != 4 {
		t.Errorf("got %d rooms, want 4", len(cfg.Rooms))
	}
}

func TestLoadFromEnvironment(t *testing.T) {
	t.Setenv("PORT", "3000")
	t.Setenv("DB_PATH", "test.db")
	t.Setenv("RETENTION_DAYS", "7")

	cfg := Load()

	if cfg.Port != "3000" || cfg.DBPath != "test.db" {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if cfg.MessageRetention != 7*24*time.Hour {
		t.Errorf("MessageRetention = %v, want 7 days", cfg.MessageRetention)
	}
}

func TestInvalidRetentionFallsBackToDefault(t *testing.T) {
	for _, value := range []string{"abc", "-5", "0"} {
		t.Setenv("RETENTION_DAYS", value)

		if got := Load().MessageRetention; got != 30*24*time.Hour {
			t.Errorf("RETENTION_DAYS=%q gave %v, want 30 days", value, got)
		}
	}
}