package menubar

import "testing"

func TestGetSunPowerEmoji(t *testing.T) {
	tests := []struct {
		power float64
		want  string
	}{
		{700, "☀️"},
		{600, "☀️"},
		{500, "🌤️"},
		{400, "🌤️"},
		{250, "⛅️"},
		{150, "🌥️"},
		{50, "☁️"},
		{10, "☁️"},
		{5, "🌚"},
		{0, "🌚"},
	}

	for _, tt := range tests {
		got := GetSunPowerEmoji(tt.power)
		if got != tt.want {
			t.Errorf("GetSunPowerEmoji(%.0f) = %v, want %v", tt.power, got, tt.want)
		}
	}
}
