package menubar

import (
	"testing"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/display"
)

func TestStreamSourceCollectsDistinctEntities(t *testing.T) {
	s := streamSource{
		title: []config.Item{
			{Entity: "sensor.pv"},
			{Entity: "sensor.yield"},
		},
		menu: []config.Item{
			// The same entity in both places must be subscribed once.
			{Entity: "sensor.pv"},
			{Entity: "sensor.battery"},
		},
	}

	got := s.entities()
	want := []string{"sensor.pv", "sensor.yield", "sensor.battery"}

	if len(got) != len(want) {
		t.Fatalf("entities() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entities() = %v, want %v (configuration order)", got, want)
		}
	}
}

func TestStreamSourceEntitiesEmpty(t *testing.T) {
	if got := (streamSource{}).entities(); len(got) != 0 {
		t.Errorf("entities() = %v, want none", got)
	}
}

func TestSourceForPicksTheStreamWhenHomeAssistantIsConfigured(t *testing.T) {
	cfg := &config.Config{
		UpdateTimeSec: 10,
		HomeAssistant: &config.HomeAssistant{
			URL:   "http://ha:8123",
			Token: "t",
			Title: []config.Item{{Entity: "sensor.pv", Style: display.Style{Format: "%.0f W"}}},
		},
	}

	if _, ok := sourceFor(cfg).(streamSource); !ok {
		t.Errorf("sourceFor returned %T, want streamSource", sourceFor(cfg))
	}
}

func TestSourceForFallsBackToPollingWhenAsked(t *testing.T) {
	cfg := &config.Config{
		UpdateTimeSec: 10,
		HomeAssistant: &config.HomeAssistant{
			URL:       "http://ha:8123",
			Token:     "t",
			Transport: config.TransportREST,
			Title:     []config.Item{{Entity: "sensor.pv", Style: display.Style{Format: "%.0f W"}}},
		},
	}

	if _, ok := sourceFor(cfg).(pollSource); !ok {
		t.Errorf("sourceFor returned %T, want pollSource", sourceFor(cfg))
	}
}

func TestSourceForUsesPollingForScrape(t *testing.T) {
	cfg := &config.Config{
		UpdateTimeSec: 10,
		Scrape: &config.Scrape{
			URL:   "http://inverter/status.html",
			Title: []config.Item{{Style: display.Style{Format: "%.0f W"}}},
		},
	}

	// A status page cannot push, so this source has to keep polling.
	if _, ok := sourceFor(cfg).(pollSource); !ok {
		t.Errorf("sourceFor returned %T, want pollSource", sourceFor(cfg))
	}
}
