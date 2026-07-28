// Package menubar manages the macOS menu bar display, showing solar power data with emoji indicators.
// It polls measurements at configured intervals and updates the menu bar title.
package menubar

import (
	"context"
	"fmt"
	"log"
	"time"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/measurement"

	"github.com/caseymrm/menuet/v2"
)

// MacMenuBar starts a ticker that periodically updates the menu bar with solar measurements.
// It performs an initial update immediately, then updates at the configured interval.
// The function blocks until the context is cancelled.
func MacMenuBar(ctx context.Context, cfg *config.Config) {
	updateMenuBar(cfg)

	ticker := time.NewTicker(cfg.UpdateTimeSec)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			updateMenuBar(cfg)
		case <-ctx.Done():
			return
		}
	}
}

// updateMenuBar fetches current measurements and updates the menu bar display.
func updateMenuBar(cfg *config.Config) {
	measurements, err := measurement.GetMeasurements(cfg.URL, cfg.Username, cfg.Password)

	if err != nil {
		log.Println(err)
		menuet.App().SetMenuState(&menuet.MenuState{
			Title: "??? W · ??? kWh",
		})
		return
	}

	out := fmt.Sprintf(
		"%v %.0f W · %.1f kWh",
		GetSunPowerEmoji(measurements[measurement.KeyPowerNow]),
		measurements[measurement.KeyPowerNow],
		measurements[measurement.KeyEnergyToday],
	)
	menuet.App().SetMenuState(&menuet.MenuState{
		Title: out,
	})

	menuet.App().Label = "Solarmac"
}

// getSunPowerEmoji returns an emoji representing the current power output level.
// Ranges: ☀️ (≥600W), 🌤️ (≥400W), ⛅️ (≥200W), 🌥️ (≥100W), ☁️ (≥10W), 🌚 (<10W)
// Exported for testing.
func GetSunPowerEmoji(power float64) string {
	if power >= 600 {
		return "☀️"
	}
	if power >= 400 {
		return "🌤️"
	}
	if power >= 200 {
		return "⛅️"
	}
	if power >= 100 {
		return "🌥️"
	}
	if power >= 10 {
		return "☁️"
	}
	return "🌚"
}
