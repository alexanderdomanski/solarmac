package setup

import (
	"strings"
	"testing"

	"go.domanski.cloud/solarmac/internal/hass"
)

// sampleStates mirrors the shape of a real Home Assistant instance: a mix of domains,
// units, text states and unavailable entities.
var sampleStates = []hass.State{
	{
		EntityID: "sensor.haustechnik_pv_produktion",
		State:    "14038.0",
		Attributes: map[string]any{
			"unit_of_measurement": "W",
			"friendly_name":       "PV Produktion",
		},
	},
	{
		EntityID: "sensor.haustechnik_pv_ertrag_heute",
		State:    "48.23",
		Attributes: map[string]any{
			"unit_of_measurement": "kWh",
			"friendly_name":       "Ertrag heute",
		},
	},
	{
		EntityID: "sensor.haustechnik_batterie_ladezustand",
		State:    "100.0",
		Attributes: map[string]any{
			"unit_of_measurement": "%",
			"friendly_name":       "Batterie State of capacity",
		},
	},
	{
		EntityID:   "sensor.haustechnik_wechselrichter_master_status",
		State:      "On-grid",
		Attributes: map[string]any{"friendly_name": "Wechselrichter Master Device status"},
	},
	{
		EntityID:   "switch.haustechnik_wechselrichter_master",
		State:      "on",
		Attributes: map[string]any{"friendly_name": "Wechselrichter Master"},
	},
	{
		EntityID:   "sensor.garage_klima_battery",
		State:      "unavailable",
		Attributes: map[string]any{"unit_of_measurement": "%", "friendly_name": "H&T Garage Battery"},
	},
}

// ids extracts the entity IDs of a candidate slice for compact assertions.
func ids(candidates []Candidate) []string {
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		out = append(out, candidate.EntityID)
	}
	return out
}

func TestFilterEntitiesMatchesEntityID(t *testing.T) {
	got := ids(FilterEntities(sampleStates, "ladezustand"))

	if len(got) != 1 || got[0] != "sensor.haustechnik_batterie_ladezustand" {
		t.Errorf("FilterEntities = %v, want the state-of-charge sensor", got)
	}
}

func TestFilterEntitiesMatchesFriendlyName(t *testing.T) {
	got := ids(FilterEntities(sampleStates, "Ertrag"))

	if len(got) != 1 || got[0] != "sensor.haustechnik_pv_ertrag_heute" {
		t.Errorf("FilterEntities = %v, want the daily yield sensor", got)
	}
}

func TestFilterEntitiesIsCaseInsensitive(t *testing.T) {
	lower := ids(FilterEntities(sampleStates, "produktion"))
	upper := ids(FilterEntities(sampleStates, "PRODUKTION"))

	if len(lower) != 1 || len(upper) != 1 || lower[0] != upper[0] {
		t.Errorf("case must not matter: %v vs %v", lower, upper)
	}
}

func TestFilterEntitiesEmptyQueryReturnsEverything(t *testing.T) {
	if got := FilterEntities(sampleStates, ""); len(got) != len(sampleStates) {
		t.Errorf("len = %d, want %d", len(got), len(sampleStates))
	}
}

func TestFilterEntitiesSortsByEntityID(t *testing.T) {
	got := ids(FilterEntities(sampleStates, ""))

	for i := 1; i < len(got); i++ {
		if got[i-1] > got[i] {
			t.Fatalf("result is not sorted: %v", got)
		}
	}
}

func TestFilterEntitiesMatchesAcrossDomains(t *testing.T) {
	got := ids(FilterEntities(sampleStates, "wechselrichter_master"))

	if len(got) != 2 {
		t.Fatalf("FilterEntities = %v, want both the sensor and the switch", got)
	}
}

func TestFilterEntitiesFindsNothing(t *testing.T) {
	if got := FilterEntities(sampleStates, "kein treffer"); len(got) != 0 {
		t.Errorf("FilterEntities = %v, want no results", got)
	}
}

func TestCandidateDescribesValueAndUnit(t *testing.T) {
	candidates := FilterEntities(sampleStates, "produktion")
	if len(candidates) != 1 {
		t.Fatalf("expected exactly one candidate, got %d", len(candidates))
	}

	line := candidates[0].String()
	for _, want := range []string{"sensor.haustechnik_pv_produktion", "PV Produktion", "14038.0", "W"} {
		if !strings.Contains(line, want) {
			t.Errorf("candidate line %q is missing %q", line, want)
		}
	}
}

func TestCandidateFallsBackToEntityIDAsName(t *testing.T) {
	states := []hass.State{{EntityID: "sensor.nameless", State: "7"}}

	candidate := FilterEntities(states, "")[0]
	if candidate.Name != "sensor.nameless" {
		t.Errorf("Name = %q, want the entity ID as fallback", candidate.Name)
	}
}

func TestCandidateMarksUnavailableEntities(t *testing.T) {
	candidate := FilterEntities(sampleStates, "garage")[0]

	if !strings.Contains(candidate.String(), "unavailable") {
		t.Errorf("candidate line %q should reveal that the entity has no value", candidate.String())
	}
}

func TestSuggestFormatFromUnit(t *testing.T) {
	tests := []struct {
		unit  string
		state string
		want  string
	}{
		{"W", "14038.0", "%.0f W"},
		{"kWh", "48.23", "%.1f kWh"},
		{"kW", "0.444", "%.2f kW"},
		{"%", "100.0", "%.0f %%"},
		{"°C", "21.4", "%.1f °C"},
		{"V", "803.3", "%.1f V"},
		{"", "On-grid", ""},
		{"", "14038.0", "%.0f"},
	}

	for _, tt := range tests {
		t.Run(tt.unit+"/"+tt.state, func(t *testing.T) {
			if got := SuggestFormat(tt.unit, tt.state); got != tt.want {
				t.Errorf("SuggestFormat(%q, %q) = %q, want %q", tt.unit, tt.state, got, tt.want)
			}
		})
	}
}

func TestSuggestRampFromUnit(t *testing.T) {
	tests := []struct {
		unit string
		want string
	}{
		{"W", PowerRampName},
		{"%", BatteryRampName},
		{"kWh", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.unit, func(t *testing.T) {
			if got := SuggestRamp(tt.unit); got != tt.want {
				t.Errorf("SuggestRamp(%q) = %q, want %q", tt.unit, got, tt.want)
			}
		})
	}
}
