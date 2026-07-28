package display

import "testing"

// pvRamp is deliberately unsorted to prove that Emoji does not depend on order.
var pvRamp = Ramp{
	{Min: 100, Emoji: "☁️"},
	{Min: 12000, Emoji: "☀️"},
	{Min: 0, Emoji: "🌚"},
	{Min: 4000, Emoji: "⛅️"},
}

// gridRamp covers negative thresholds; Home Assistant reports export as negative.
var gridRamp = Ramp{
	{Min: 0.05, Emoji: "📥"},
	{Min: -0.05, Emoji: "⚖️"},
	{Min: -99, Emoji: "📤"},
}

func TestRampEmoji(t *testing.T) {
	tests := []struct {
		name  string
		ramp  Ramp
		value float64
		want  string
	}{
		{"highest matching step wins", pvRamp, 14038, "☀️"},
		{"exact threshold counts as match", pvRamp, 12000, "☀️"},
		{"just below falls through", pvRamp, 11999, "⛅️"},
		{"middle step", pvRamp, 4000, "⛅️"},
		{"lowest step", pvRamp, 0, "🌚"},
		{"below all steps yields nothing", pvRamp, -1, ""},
		{"empty ramp yields nothing", Ramp{}, 500, ""},
		{"nil ramp yields nothing", nil, 500, ""},
		{"negative threshold, export", gridRamp, -13.8, "📤"},
		{"negative threshold, balanced", gridRamp, 0, "⚖️"},
		{"negative threshold, import", gridRamp, 0.444, "📥"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.ramp.Emoji(tt.value); got != tt.want {
				t.Errorf("Emoji(%v) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestRendererRender(t *testing.T) {
	on := Renderer{Enabled: true, Ramps: map[string]Ramp{"pv": pvRamp}}
	off := Renderer{Enabled: false, Ramps: map[string]Ramp{"pv": pvRamp}}

	tests := []struct {
		name     string
		renderer Renderer
		style    Style
		raw      string
		unit     string
		want     string
	}{
		{
			name:     "float format without ramp",
			renderer: on,
			style:    Style{Format: "%.0f W"},
			raw:      "14038.0",
			unit:     "W",
			want:     "14038 W",
		},
		{
			name:     "float format with ramp prefixes emoji",
			renderer: on,
			style:    Style{Format: "%.0f W", Ramp: "pv"},
			raw:      "14038.0",
			want:     "☀️ 14038 W",
		},
		{
			name:     "value below all ramp steps stays bare",
			renderer: on,
			style:    Style{Format: "%.0f W", Ramp: "pv"},
			raw:      "-5",
			want:     "-5 W",
		},
		{
			name:     "disabled renderer suppresses emoji",
			renderer: off,
			style:    Style{Format: "%.0f W", Ramp: "pv"},
			raw:      "14038.0",
			want:     "14038 W",
		},
		{
			name:     "unknown ramp name is ignored",
			renderer: on,
			style:    Style{Format: "%.0f W", Ramp: "nope"},
			raw:      "14038.0",
			want:     "14038 W",
		},
		{
			name:     "escaped percent renders literally",
			renderer: on,
			style:    Style{Format: "%.0f %%"},
			raw:      "100.0",
			want:     "100 %",
		},
		{
			name:     "string format passes state through",
			renderer: on,
			style:    Style{Format: "%s"},
			raw:      "On-grid",
			want:     "On-grid",
		},
		{
			name:     "empty format falls back to state and unit",
			renderer: on,
			style:    Style{},
			raw:      "48.23",
			unit:     "kWh",
			want:     "48.23 kWh",
		},
		{
			name:     "empty format without unit yields bare state",
			renderer: on,
			style:    Style{},
			raw:      "On-grid",
			want:     "On-grid",
		},
		{
			name:     "format without directive is literal",
			renderer: on,
			style:    Style{Format: "fixed"},
			raw:      "123",
			want:     "fixed",
		},
		{
			name:     "text state with float format degrades gracefully",
			renderer: on,
			style:    Style{Format: "%.1f W"},
			raw:      "On-grid",
			want:     Unavailable,
		},
		{
			name:     "unavailable state",
			renderer: on,
			style:    Style{Format: "%.0f W"},
			raw:      "unavailable",
			want:     Unavailable,
		},
		{
			name:     "unknown state",
			renderer: on,
			style:    Style{Format: "%.0f W"},
			raw:      "unknown",
			want:     Unavailable,
		},
		{
			name:     "empty state",
			renderer: on,
			style:    Style{Format: "%.0f W"},
			raw:      "",
			want:     Unavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.renderer.Render(tt.style, tt.raw, tt.unit)
			if got != tt.want {
				t.Errorf("Render(%+v, %q, %q) = %q, want %q", tt.style, tt.raw, tt.unit, got, tt.want)
			}
		})
	}
}

func TestFormatVerb(t *testing.T) {
	tests := []struct {
		format string
		want   verbKind
	}{
		{"", verbNone},
		{"fixed", verbNone},
		{"100%%", verbNone},
		{"%.0f W", verbFloat},
		{"%8.2f kWh", verbFloat},
		{"%e", verbFloat},
		{"%g", verbFloat},
		{"%.0f %%", verbFloat},
		{"%%%.1f", verbFloat},
		{"%s", verbString},
		{"%v", verbString},
		{"%q", verbString},
		{"%d", verbOther},
	}

	for _, tt := range tests {
		t.Run(tt.format, func(t *testing.T) {
			if got := formatVerb(tt.format); got != tt.want {
				t.Errorf("formatVerb(%q) = %v, want %v", tt.format, got, tt.want)
			}
		})
	}
}

func TestRenderable(t *testing.T) {
	tests := []struct {
		format string
		want   bool
	}{
		{"", false},
		{"%.0f W", true},
		{"%s", true},
		{"%d", false},
		{"literal", false},
	}

	for _, tt := range tests {
		t.Run(tt.format, func(t *testing.T) {
			if got := Renderable(tt.format); got != tt.want {
				t.Errorf("Renderable(%q) = %v, want %v", tt.format, got, tt.want)
			}
		})
	}
}
