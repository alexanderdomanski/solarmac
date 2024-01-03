package menubar

import (
	"fmt"
	"log"
	"time"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/measurement"

	"github.com/caseymrm/menuet"
)

func MacMenuBar(cfg *config.Config) {
	ticker := time.NewTicker(cfg.UpdateTimeSec)

	for {
		select {
		case <-ticker.C:
			updateMenuBar(cfg)
		}
	}
}

func updateMenuBar(cfg *config.Config) {
	measurements, err := measurement.GetMeasurements(cfg.URL, cfg.Username, cfg.Password)

	if err != nil {
		log.Println(err)
		return
	}

	out := fmt.Sprintf(
		"%v %v W · %v kWh",
		getSunPowerEmoji(measurements["power_now_W"]),
		measurements["power_now_W"],
		measurements["energy_today_kWh"],
	)
	menuet.App().SetMenuState(&menuet.MenuState{
		Title: out,
	})

	menuet.App().Label = "Solarmac"
}

func getSunPowerEmoji(power float64) string {
	if power >= 600 {
		return "☀️"
	} else if power >= 400 {
		return "🌤️"
	} else if power >= 200 {
		return "⛅️"
	} else if power >= 100 {
		return "🌥️"
	} else if power >= 10 {
		return "☁️"
	} else {
		return "🌚"
	}
}
