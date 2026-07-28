// Package display turns raw measurement values into the strings shown in the menu bar.
// It is deliberately source-agnostic: values may originate from a scraped HTML page or
// from Home Assistant, and both are rendered through the same styles and emoji ramps.
package display

import (
	"fmt"
	"strconv"
)

// Unavailable is shown instead of a value whenever the source reports no usable state.
const Unavailable = "—"

// Style describes how a single value is presented.
type Style struct {
	// Label names the value in the dropdown. Unused for menu bar title items.
	Label string
	// Format is a printf format string with exactly one verb, for example "%.0f W".
	// An empty Format falls back to the raw value followed by its unit.
	Format string
	// Ramp is the name of the emoji ramp to prefix, or empty for no emoji.
	Ramp string
}

// Step maps a lower bound to an emoji.
type Step struct {
	Min   float64
	Emoji string
}

// Ramp is a set of steps. Order is irrelevant; the highest matching step wins.
type Ramp []Step

// Emoji returns the emoji of the highest step whose Min is at or below value.
// It returns an empty string when the ramp is empty or value is below every step.
func (r Ramp) Emoji(value float64) string {
	best := -1

	for i, step := range r {
		if value < step.Min {
			continue
		}
		if best == -1 || step.Min > r[best].Min {
			best = i
		}
	}

	if best == -1 {
		return ""
	}

	return r[best].Emoji
}

// Renderer renders styled values using a set of named ramps.
type Renderer struct {
	// Ramps holds the ramps available to Style.Ramp, keyed by name.
	Ramps map[string]Ramp
	// Enabled switches emoji output on or off globally.
	Enabled bool
}

// Render formats raw according to style. unit is the source-reported unit and is only
// used when style.Format is empty. Values that cannot be rendered as requested yield
// Unavailable rather than printf error text such as "%!f(string=On-grid)".
func (r Renderer) Render(style Style, raw, unit string) string {
	if !usable(raw) {
		return Unavailable
	}

	text, ok := format(style.Format, raw, unit)
	if !ok {
		return Unavailable
	}

	emoji := r.emoji(style.Ramp, raw)
	if emoji == "" {
		return text
	}

	return emoji + " " + text
}

// emoji resolves the named ramp for the given raw value.
// It yields an empty string when emojis are off, the ramp is unknown,
// the value is not numeric, or no step matches.
func (r Renderer) emoji(name, raw string) string {
	if !r.Enabled || name == "" {
		return ""
	}

	ramp, ok := r.Ramps[name]
	if !ok {
		return ""
	}

	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return ""
	}

	return ramp.Emoji(value)
}

// Renderable reports whether a format string carries a verb this package can fill.
// Configuration loading uses it to reject formats before the application starts.
func Renderable(f string) bool {
	switch formatVerb(f) {
	case verbFloat, verbString:
		return true
	default:
		return false
	}
}

// format applies the printf format to raw, reporting false if raw does not fit the verb.
func format(f, raw, unit string) (string, bool) {
	switch formatVerb(f) {
	case verbFloat:
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return "", false
		}
		return fmt.Sprintf(f, value), true

	case verbString:
		return fmt.Sprintf(f, raw), true

	case verbOther:
		// Integer and similar verbs are rejected during config validation. Handle them
		// defensively here so a direct API caller cannot produce printf error text.
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return "", false
		}
		return fmt.Sprintf(f, int64(value)), true

	default: // verbNone
		if f != "" {
			return f, true
		}
		if unit != "" {
			return raw + " " + unit, true
		}
		return raw, true
	}
}

// usable reports whether raw carries a value. Home Assistant uses the literals
// "unavailable" and "unknown" for entities that currently hold none.
func usable(raw string) bool {
	switch raw {
	case "", "unavailable", "unknown":
		return false
	default:
		return true
	}
}

// verbKind classifies the first printf verb of a format string.
type verbKind int

const (
	verbNone verbKind = iota
	verbFloat
	verbString
	verbOther
)

// formatVerb reports the kind of the first printf verb in f, skipping escaped "%%".
func formatVerb(f string) verbKind {
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			continue
		}

		// "%%" is a literal percent sign, not a verb.
		if i+1 < len(f) && f[i+1] == '%' {
			i++
			continue
		}

		for j := i + 1; j < len(f); j++ {
			switch c := f[j]; {
			// Flags, width and precision precede the verb.
			case c >= '0' && c <= '9', c == '.', c == '-', c == '+', c == ' ', c == '#':
				continue
			default:
				return classify(c)
			}
		}

		// A trailing "%" without a verb.
		return verbNone
	}

	return verbNone
}

// classify maps a printf verb character to its kind.
func classify(verb byte) verbKind {
	switch verb {
	case 'f', 'F', 'e', 'E', 'g', 'G':
		return verbFloat
	case 's', 'v', 'q':
		return verbString
	default:
		return verbOther
	}
}
