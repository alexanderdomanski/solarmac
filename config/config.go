package config

import (
	"fmt"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	URL           string
	Username      string
	Password      string
	UpdateTimeSec time.Duration
}

func Load() (*Config, error) {
	vp := viper.New()

	vp.SetConfigName("config")
	vp.SetConfigType("yaml")

	vp.AddConfigPath("$HOME/.solarmac")
	vp.AddConfigPath(".")

	viper.SetDefault("username", "admin")
	viper.SetDefault("password", "admin")
	viper.SetDefault("update_time_s", 5)

	err := vp.ReadInConfig()

	if err != nil {
		return nil, fmt.Errorf("config.Load: %s", err)
	}

	return &Config{
		URL:           vp.GetString("url"),
		Username:      vp.GetString("username"),
		Password:      vp.GetString("password"),
		UpdateTimeSec: time.Duration(vp.GetInt("update_time_s")) * time.Second,
	}, nil
}
