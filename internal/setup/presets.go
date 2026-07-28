package setup

import "strings"

// PowerRampName is the ramp name the wizard writes for the derived power ramp.
// Presets reference it so a generated configuration resolves without further edits.
const PowerRampName = "pv"

// BatteryRampName is the ramp name the wizard writes for a state-of-charge ramp.
const BatteryRampName = "soc"

// PresetItem is one value a preset knows how to extract from a status page.
type PresetItem struct {
	// Label names the value in the dropdown. Title items do not need one.
	Label string
	// Pattern is a regular expression with exactly one capture group.
	Pattern string
	// Format is the printf format used to render the captured value.
	Format string
	// Ramp is the emoji ramp to attach, or empty for no emoji.
	Ramp string
}

// Preset describes a known inverter status page, so the wizard can offer working
// regular expressions instead of asking the user to write them.
type Preset struct {
	ID      string
	Name    string
	URLHint string
	Title   []PresetItem
	Menu    []PresetItem
}

// presets is the registry. Adding hardware means adding an entry here; nothing else
// in the wizard needs to change.
var presets = []Preset{
	{
		ID: "deye",
		// The same firmware ships under several brands, so the name lists both to help
		// owners of a rebranded stick recognise it.
		Name:    "Deye / Solarman WiFi stick (status.html)",
		URLHint: "http://<ip>/status.html",
		Title: []PresetItem{
			{
				Pattern: `var webdata_now_p = "([^"]+)";`,
				Format:  "%.0f W",
				Ramp:    PowerRampName,
			},
			{
				Pattern: `var webdata_today_e = "([^"]+)";`,
				Format:  "%.1f kWh",
			},
		},
		Menu: []PresetItem{
			{
				Label:   "Total yield",
				Pattern: `var webdata_total_e = "([^"]+)";`,
				Format:  "%.1f kWh",
			},
		},
	},
}

// Presets returns all known presets.
func Presets() []Preset {
	out := make([]Preset, len(presets))
	copy(out, presets)
	return out
}

// PresetNames returns the preset names in registry order, for use in a prompt list.
func PresetNames() []string {
	names := make([]string, 0, len(presets))
	for _, preset := range presets {
		names = append(names, preset.Name)
	}
	return names
}

// PresetByID looks a preset up by its identifier, ignoring case.
func PresetByID(id string) (Preset, bool) {
	for _, preset := range presets {
		if strings.EqualFold(preset.ID, id) {
			return preset, true
		}
	}
	return Preset{}, false
}
