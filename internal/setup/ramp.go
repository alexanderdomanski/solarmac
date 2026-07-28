package setup

import (
	"fmt"
	"math"

	"go.domanski.cloud/solarmac/internal/display"
)

// powerStep is one rung of the weather ramp, expressed as a fraction of peak power.
// Fractions keep the ramp meaningful across plant sizes: the same shape describes a
// 600 W balcony module and a 14 kW rooftop installation.
type powerStep struct {
	fraction float64
	emoji    string
}

// powerSteps descends from full sun to dusk. The catch-all step at zero is added
// separately by DerivePowerRamp, so it can never be lost to rounding.
var powerSteps = []powerStep{
	{0.85, "☀️"},
	{0.57, "🌤️"},
	{0.28, "⛅️"},
	{0.11, "🌥️"},
	{0.007, "☁️"},
}

// darkEmoji is the catch-all for "no meaningful production".
const darkEmoji = "🌚"

// DerivePowerRamp turns a plant's peak power into emoji thresholds in the same unit.
// Thresholds are rounded to readable numbers and de-duplicated: on small plants two
// fractions can round to the same value, and duplicate thresholds are a configuration
// error because the winning step would then depend on iteration order.
func DerivePowerRamp(peak float64) (display.Ramp, error) {
	if peak <= 0 {
		return nil, fmt.Errorf("peak power must be positive, got %v", peak)
	}

	ramp := make(display.Ramp, 0, len(powerSteps)+1)

	for _, step := range powerSteps {
		threshold := roundThreshold(peak * step.fraction)

		// Drop a rung that rounded down to the catch-all, or onto its predecessor.
		if threshold <= 0 {
			continue
		}
		if len(ramp) > 0 && threshold >= ramp[len(ramp)-1].Min {
			continue
		}

		ramp = append(ramp, display.Step{Min: threshold, Emoji: step.emoji})
	}

	return append(ramp, display.Step{Min: 0, Emoji: darkEmoji}), nil
}

// BatteryRamp returns a fixed ramp for a state-of-charge sensor. Percent is universal,
// so unlike power this needs no knowledge of the installation.
func BatteryRamp() display.Ramp {
	return display.Ramp{
		{Min: 80, Emoji: "🟩"},
		{Min: 50, Emoji: "🟨"},
		{Min: 20, Emoji: "🟧"},
		{Min: 0, Emoji: "🟥"},
	}
}

// roundThreshold rounds a derived threshold to a value that reads well in a config file.
// Larger numbers tolerate coarser steps, so the granularity scales with magnitude.
func roundThreshold(value float64) float64 {
	switch {
	case value >= 1000:
		return math.Round(value/500) * 500
	case value >= 100:
		return math.Round(value/50) * 50
	default:
		return math.Round(value/10) * 10
	}
}
