// Package config handles loading and parsing application configuration from YAML files.
// Configuration is read from ~/.solarmac/config.yaml or ./config.yaml.
package config

import (
	"fmt"
	"time"

	"github.com/spf13/viper"
)

// Config holds the application configuration for solar panel monitoring.
type Config struct {
	URL           string        // URL of the solar inverter status page
	Username      string        // Basic auth username
	Password      string        // Basic auth password
	UpdateTimeSec time.Duration // Polling interval for measurements
}

// Load reads configuration from ~/.solarmac/config.yaml or ./config.yaml.
// If configPath is provided, it reads from that location instead.
// Returns an error if the config file cannot be read or parsed.
func Load(configPath ...string) (*Config, error) {
	vp := viper.New()

	vp.SetConfigName("config")
	vp.SetConfigType("yaml")

	if len(configPath) > 0 && configPath[0] != "" {
		vp.SetConfigFile(configPath[0])
	} else {
		vp.AddConfigPath("$HOME/.solarmac")
		vp.AddConfigPath(".")
	}

	vp.SetDefault("username", "admin")
	vp.SetDefault("password", "admin")
	vp.SetDefault("update_time_s", 5)

	err := vp.ReadInConfig()

	if err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	cfg := &Config{
		URL:           vp.GetString("url"),
		Username:      vp.GetString("username"),
		Password:      vp.GetString("password"),
		UpdateTimeSec: time.Duration(vp.GetInt("update_time_s")) * time.Second,
	}

	if cfg.URL == "" {
		return nil, fmt.Errorf("url is required in config")
	}

	if cfg.UpdateTimeSec <= 0 {
		return nil, fmt.Errorf("update_time_s must be positive")
	}

	return cfg, nil
}
