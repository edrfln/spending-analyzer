package config

import (
	"fmt"

	"github.com/caarlos0/env/v11"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Host       string   `env:"HOST" envDefault:"127.0.0.1"`
	Port       int      `env:"PORT" envDefault:"8080"`
	Env        string   `env:"ENV" envDefault:"development"`
	DBPath     string   `env:"DB_PATH" envDefault:"data/spending.db"`
	OwnerNames []string `env:"OWNER_NAMES" envSeparator:"," envDefault:"JOHN DOE"`
}

// Load parses environment variables into a Config struct.
func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}
	return cfg, nil
}
