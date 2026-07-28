package menubar

import (
	"strings"
	"testing"
	"time"

	"go.domanski.cloud/solarmac/internal/display"

	"github.com/caseymrm/menuet/v2"
)

// testRenderer resolves a power ramp for the builder tests.
var testRenderer = display.Renderer{
	Enabled: true,
	Ramps: map[string]display.Ramp{
		"pv": {{Min: 12000, Emoji: "☀️"}, {Min: 100, Emoji: "☁️"}, {Min: 0, Emoji: "🌚"}},
	},
}

// texts extracts the text of every regular item, marking separators.
func texts(items []menuet.MenuItem) []string {
	out := make([]string, 0, len(items))

	for _, item := range items {
		switch concrete := item.(type) {
		case menuet.Regular:
			out = append(out, concrete.Text)
		case menuet.Separator:
			out = append(out, "---")
		default:
			out = append(out, "?")
		}
	}

	return out
}

func TestBuildTitle(t *testing.T) {
	tests := []struct {
		name   string
		values []value
		want   string
	}{
		{
			name: "values are joined",
			values: []value{
				{Style: display.Style{Format: "%.0f W", Ramp: "pv"}, Raw: "14038", Unit: "W"},
				{Style: display.Style{Format: "%.1f kWh"}, Raw: "48.23", Unit: "kWh"},
			},
			want: "☀️ 14038 W · 48.2 kWh",
		},
		{
			name: "a missing value does not hide the others",
			values: []value{
				{Style: display.Style{Format: "%.0f W"}, Raw: ""},
				{Style: display.Style{Format: "%.1f kWh"}, Raw: "48.23"},
			},
			want: display.Unavailable + " · 48.2 kWh",
		},
		{
			name: "everything missing",
			values: []value{
				{Style: display.Style{Format: "%.0f W"}, Raw: ""},
				{Style: display.Style{Format: "%.1f kWh"}, Raw: "unavailable"},
			},
			want: display.Unavailable + " · " + display.Unavailable,
		},
		{
			name:   "no items at all",
			values: nil,
			want:   display.Unavailable,
		},
		{
			name: "single value",
			values: []value{
				{Style: display.Style{Format: "%.0f W", Ramp: "pv"}, Raw: "50"},
			},
			want: "🌚 50 W",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildTitle(tt.values, testRenderer); got != tt.want {
				t.Errorf("buildTitle() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildMenuLabels(t *testing.T) {
	tests := []struct {
		name  string
		value value
		want  string
	}{
		{
			name:  "configured label wins",
			value: value{Style: display.Style{Label: "Batterie", Format: "%.0f %%"}, Label: "From source", Raw: "100"},
			want:  "Batterie: 100 %",
		},
		{
			name:  "source label is the fallback",
			value: value{Style: display.Style{Format: "%.1f kWh"}, Label: "Total yield", Raw: "424.3"},
			want:  "Total yield: 424.3 kWh",
		},
		{
			name:  "without any label only the value shows",
			value: value{Style: display.Style{Format: "%.0f W"}, Raw: "7006"},
			want:  "7006 W",
		},
		{
			name:  "an unavailable value keeps its label",
			value: value{Style: display.Style{Label: "Netz", Format: "%.2f kW"}, Raw: "unavailable"},
			want:  "Netz: " + display.Unavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := buildMenu([]value{tt.value}, testRenderer, time.Time{}, nil)

			if len(items) == 0 {
				t.Fatal("buildMenu returned nothing")
			}
			if got := texts(items)[0]; got != tt.want {
				t.Errorf("first item = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildMenuAppendsStatusSection(t *testing.T) {
	updated := time.Date(2026, 7, 28, 13, 7, 42, 0, time.Local)

	items := buildMenu([]value{
		{Style: display.Style{Label: "Verbrauch", Format: "%.2f kW"}, Raw: "1.23"},
	}, testRenderer, updated, nil)

	got := texts(items)
	if len(got) != 3 {
		t.Fatalf("items = %v, want value, separator and timestamp", got)
	}
	if got[1] != "---" {
		t.Errorf("items[1] = %q, want a separator", got[1])
	}
	if !strings.Contains(got[2], "13:07:42") {
		t.Errorf("items[2] = %q, want the update time", got[2])
	}
}

func TestBuildMenuShowsNeverUpdated(t *testing.T) {
	items := buildMenu(nil, testRenderer, time.Time{}, nil)

	got := texts(items)
	if len(got) == 0 {
		t.Fatal("buildMenu returned nothing")
	}
	if !strings.Contains(got[len(got)-1], "never") {
		t.Errorf("last item = %q, want it to state that no update happened yet", got[len(got)-1])
	}
}

func TestBuildMenuReportsTheLastError(t *testing.T) {
	items := buildMenu([]value{
		{Style: display.Style{Label: "Verbrauch", Format: "%.2f kW"}, Raw: "1.23"},
	}, testRenderer, time.Now(), errString("connection refused"))

	got := texts(items)
	last := got[len(got)-1]

	if !strings.Contains(last, "connection refused") {
		t.Errorf("last item = %q, want it to name the failure", last)
	}
}

func TestBuildMenuUsesTheSystemFont(t *testing.T) {
	// Monospaced rows look foreign in a macOS menu, and since labels differ in length
	// the values would not line up anyway.
	items := buildMenu([]value{
		{Style: display.Style{Label: "Verbrauch", Format: "%.2f kW"}, Raw: "1.23"},
	}, testRenderer, time.Now(), nil)

	regular, ok := items[0].(menuet.Regular)
	if !ok {
		t.Fatalf("items[0] is %T, want menuet.Regular", items[0])
	}
	if regular.Monospaced {
		t.Error("value rows should use the system font")
	}
	if regular.FontSize != 0 || regular.FontWeight != 0 {
		t.Errorf("value rows should not override the font: size %d weight %v",
			regular.FontSize, regular.FontWeight)
	}
}

// errString is a helper for building a simple error in tests.
type errString string

func (e errString) Error() string { return string(e) }
