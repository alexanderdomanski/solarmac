package setup

import (
	"testing"
)

func TestDerivePowerRampForLargeInstallation(t *testing.T) {
	ramp, err := DerivePowerRamp(14000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantMin := []float64{12000, 8000, 4000, 1500, 100, 0}
	wantEmoji := []string{"☀️", "🌤️", "⛅️", "🌥️", "☁️", "🌚"}

	if len(ramp) != len(wantMin) {
		t.Fatalf("len(ramp) = %d, want %d: %+v", len(ramp), len(wantMin), ramp)
	}
	for i, step := range ramp {
		if step.Min != wantMin[i] {
			t.Errorf("ramp[%d].Min = %v, want %v", i, step.Min, wantMin[i])
		}
		if step.Emoji != wantEmoji[i] {
			t.Errorf("ramp[%d].Emoji = %q, want %q", i, step.Emoji, wantEmoji[i])
		}
	}
}

func TestDerivePowerRampIsStrictlyDecreasing(t *testing.T) {
	// A balcony plant compresses the thresholds far enough that naive rounding would
	// produce duplicates, which the configuration loader rejects.
	peaks := []float64{100, 300, 600, 800, 2000, 5000, 9800, 14000, 30000, 100000}

	for _, peak := range peaks {
		ramp, err := DerivePowerRamp(peak)
		if err != nil {
			t.Fatalf("DerivePowerRamp(%v): unexpected error: %v", peak, err)
		}
		if len(ramp) < 2 {
			t.Errorf("DerivePowerRamp(%v) yielded %d steps, want at least 2", peak, len(ramp))
		}

		for i, step := range ramp {
			if step.Emoji == "" {
				t.Errorf("DerivePowerRamp(%v) step %d has no emoji", peak, i)
			}
			if i > 0 && step.Min >= ramp[i-1].Min {
				t.Errorf("DerivePowerRamp(%v) is not strictly decreasing: %+v", peak, ramp)
				break
			}
		}

		if last := ramp[len(ramp)-1]; last.Min != 0 {
			t.Errorf("DerivePowerRamp(%v) lowest step Min = %v, want 0", peak, last.Min)
		}
	}
}

func TestDerivePowerRampTopStepStaysBelowPeak(t *testing.T) {
	// The brightest emoji must be reachable, otherwise it would never show up.
	for _, peak := range []float64{600, 5000, 14000} {
		ramp, err := DerivePowerRamp(peak)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ramp[0].Min > peak {
			t.Errorf("DerivePowerRamp(%v) top step %v exceeds the peak", peak, ramp[0].Min)
		}
	}
}

func TestDerivePowerRampAlwaysEndsInTheDarkStep(t *testing.T) {
	// Rounding must never cost the catch-all step: at zero production the darkest
	// emoji has to win, no matter how small the installation is.
	for _, peak := range []float64{50, 100, 600, 14000} {
		ramp, err := DerivePowerRamp(peak)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		last := ramp[len(ramp)-1]
		if last.Min != 0 || last.Emoji != darkEmoji {
			t.Errorf("DerivePowerRamp(%v) ends with %+v, want min 0 and %q", peak, last, darkEmoji)
		}
		if got := ramp.Emoji(0); got != darkEmoji {
			t.Errorf("DerivePowerRamp(%v).Emoji(0) = %q, want %q", peak, got, darkEmoji)
		}
	}
}

func TestDerivePowerRampRejectsNonPositivePeak(t *testing.T) {
	for _, peak := range []float64{0, -1, -14000} {
		if _, err := DerivePowerRamp(peak); err == nil {
			t.Errorf("DerivePowerRamp(%v) should fail", peak)
		}
	}
}

func TestBatteryRamp(t *testing.T) {
	ramp := BatteryRamp()

	if len(ramp) != 4 {
		t.Fatalf("len(BatteryRamp()) = %d, want 4", len(ramp))
	}

	tests := []struct {
		percent float64
		want    string
	}{
		{100, "🟩"},
		{80, "🟩"},
		{50, "🟨"},
		{20, "🟧"},
		{0, "🟥"},
	}

	for _, tt := range tests {
		if got := ramp.Emoji(tt.percent); got != tt.want {
			t.Errorf("BatteryRamp().Emoji(%v) = %q, want %q", tt.percent, got, tt.want)
		}
	}
}

func TestRoundThreshold(t *testing.T) {
	tests := []struct {
		value float64
		want  float64
	}{
		{11900, 12000},
		{7980, 8000},
		{3920, 4000},
		{1540, 1500},
		{98, 100},
		{66, 70},
		{4.2, 0},
		{0, 0},
	}

	for _, tt := range tests {
		if got := roundThreshold(tt.value); got != tt.want {
			t.Errorf("roundThreshold(%v) = %v, want %v", tt.value, got, tt.want)
		}
	}
}
