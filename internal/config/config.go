package config

import "os"

// Config holds application settings.
type Config struct {
	Port  string
	Rooms []string
}

// Load reads settings from environment variables with sane defaults.
func Load() Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	return Config{
		Port:  port,
		Rooms: []string{"general", "tech", "gaming", "random"},
	}
}