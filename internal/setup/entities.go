package setup

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"go.domanski.cloud/solarmac/internal/hass"
)

// MaxCandidates caps how many search results the wizard lists at once. A Home Assistant
// instance easily holds a thousand entities, and an unbounded list is unusable.
const MaxCandidates = 30

// Candidate is one entity offered for selection.
type Candidate struct {
	EntityID string
	Name     string
	State    string
	Unit     string
}

// String renders the candidate as a single line for a numbered prompt list.
func (c Candidate) String() string {
	value := c.State
	if c.Unit != "" {
		value += " " + c.Unit
	}

	return fmt.Sprintf("%s — %s (%s)", c.EntityID, c.Name, value)
}

// FilterEntities returns the entities whose ID or friendly name contains query,
// sorted by entity ID. An empty query matches everything. Domains are not restricted:
// a menu bar may well show a switch or a climate state, and the search term narrows
// the list far more reliably than a guessed allow-list of domains.
func FilterEntities(states []hass.State, query string) []Candidate {
	needle := strings.ToLower(strings.TrimSpace(query))

	candidates := make([]Candidate, 0, len(states))

	for _, state := range states {
		name := state.FriendlyName()
		if name == "" {
			name = state.EntityID
		}

		if needle != "" &&
			!strings.Contains(strings.ToLower(state.EntityID), needle) &&
			!strings.Contains(strings.ToLower(name), needle) {
			continue
		}

		candidates = append(candidates, Candidate{
			EntityID: state.EntityID,
			Name:     name,
			State:    state.State,
			Unit:     state.Unit(),
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].EntityID < candidates[j].EntityID
	})

	return candidates
}

// CandidateLines renders candidates for a prompt list.
func CandidateLines(candidates []Candidate) []string {
	lines := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		lines = append(lines, candidate.String())
	}
	return lines
}

// SuggestFormat proposes a printf format from the entity's unit and current value.
// Precision follows the magnitude the unit implies: watts are whole numbers, kilowatts
// need two decimals to stay useful. A non-numeric state gets no format at all, so it
// is rendered verbatim.
func SuggestFormat(unit, state string) string {
	if _, err := strconv.ParseFloat(state, 64); err != nil {
		return ""
	}

	switch unit {
	case "":
		return "%.0f"
	case "%":
		// A literal percent sign has to be escaped in a printf format.
		return "%.0f %%"
	case "W", "Wh", "VA", "var":
		return "%.0f " + unit
	case "kW":
		return "%.2f " + unit
	default:
		return "%.1f " + unit
	}
}

// SuggestRamp proposes an emoji ramp for a unit, or an empty string when none fits.
func SuggestRamp(unit string) string {
	switch unit {
	case "W":
		return PowerRampName
	case "%":
		return BatteryRampName
	default:
		return ""
	}
}
