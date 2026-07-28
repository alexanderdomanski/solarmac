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
	// Scale multiplies the value before it is formatted and before the ramp is
	// consulted, which is how a watt sensor is shown in kilowatts. Zero means unset.
	// Because the ramp sees the scaled value, its thresholds are written in the scaled
	// unit — that is the only rule that keeps format and ramp talking about the same
	// number.
	Scale float64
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

	value, numeric := scaled(raw, style.Scale)

	text, ok := format(style.Format, raw, unit, value, numeric)
	if !ok {
		return Unavailable
	}

	if !numeric {
		return text
	}

	emoji := r.emoji(style.Ramp, value)
	if emoji == "" {
		return text
	}

	return emoji + " " + text
}

// scaled parses raw and applies the scale factor. It reports false for text values,
// which can neither be scaled nor rendered with a numeric verb.
func scaled(raw string, scale float64) (float64, bool) {
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false
	}

	if scale != 0 && scale != 1 {
		value *= scale
	}

	return value, true
}

// emoji resolves the named ramp for an already-scaled value.
// It yields an empty string when emojis are off, the ramp is unknown, or no step matches.
func (r Renderer) emoji(name string, value float64) string {
	if !r.Enabled || name == "" {
		return ""
	}

	ramp, ok := r.Ramps[name]
	if !ok {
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

// Scalable reports whether a format string can consume a scaled number. A scale factor
// on a format that shows the raw string would be silently ignored.
func Scalable(f string) bool {
	switch formatVerb(f) {
	case verbFloat, verbOther:
		return true
	default:
		return false
	}
}

// format applies the printf format. Numeric verbs use the scaled value; a string verb
// and the empty format use raw, so a text state passes through untouched.
func format(f, raw, unit string, value float64, numeric bool) (string, bool) {
	switch formatVerb(f) {
	case verbFloat:
		if !numeric {
			return "", false
		}
		return fmt.Sprintf(f, value), true

	case verbString:
		return fmt.Sprintf(f, raw), true

	case verbOther:
		// Integer and similar verbs are rejected during config validation. Handle them
		// defensively here so a direct API caller cannot produce printf error text.
		if !numeric {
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
