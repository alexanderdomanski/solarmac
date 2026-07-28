package setup

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.domanski.cloud/solarmac/internal/display"
	"go.domanski.cloud/solarmac/internal/hass"
)

// discoverTimeout bounds the entity discovery request during setup.
const discoverTimeout = 15 * time.Second

// maxTitleItems is the number of values that still fit in a menu bar title.
const maxTitleItems = 3

// StatesFunc fetches all entity states from a Home Assistant instance.
// The wizard takes it as a dependency so tests can run without a live instance.
type StatesFunc func(ctx context.Context, baseURL, token string) ([]hass.State, error)

// Options configures a wizard run.
type Options struct {
	In  io.Reader
	Out io.Writer

	// ConfigPath is where the configuration is written. Empty means the default path.
	ConfigPath string
	// TokenPath is where an interactively entered token is stored.
	TokenPath string
	// Force allows overwriting an existing configuration.
	Force bool
	// Print writes the configuration to Out instead of to disk.
	Print bool
	// States discovers entities. Nil falls back to a real Home Assistant client.
	States StatesFunc
}

// Run asks the questions, renders a configuration and either writes or prints it.
func Run(ctx context.Context, opts Options) error {
	p := NewPrompter(opts.In, opts.Out)

	states := opts.States
	if states == nil {
		states = liveStates
	}

	p.Section("solarmac setup")
	p.Print("Answers in brackets are defaults — press Enter to accept them.")

	answers := Answers{}

	source, err := p.Choose("Where do the values come from", []string{
		"Home Assistant (REST API)",
		"HTML status page (regular expressions)",
	}, 0)
	if err != nil {
		return err
	}

	powerRamp, err := askEmoji(p, &answers)
	if err != nil {
		return err
	}

	if source == 0 {
		answers.Source = SourceHomeAssistant
		if err := askHomeAssistant(ctx, p, &answers, opts, states); err != nil {
			return err
		}
	} else {
		answers.Source = SourceScrape
		if err := askScrape(p, &answers); err != nil {
			return err
		}
	}

	interval, err := p.Int("Refresh interval in seconds", 10)
	if err != nil {
		return err
	}
	if interval <= 0 {
		interval = 10
	}
	answers.UpdateTimeSec = interval

	answers.Ramps = collectRamps(answers, powerRamp)

	rendered, err := Render(answers)
	if err != nil {
		return err
	}

	return finish(p, rendered, opts)
}

// askEmoji asks whether emoji are wanted and derives the power ramp from the plant size.
// The ramp is returned rather than stored, so the answer set stays a pure description of
// what ends up in the file.
func askEmoji(p *Prompter, answers *Answers) (display.Ramp, error) {
	p.Section("Emoji")

	enabled, err := p.Confirm("Show an emoji next to the power value", true)
	if err != nil {
		return nil, err
	}

	answers.EmojiEnabled = enabled
	if !enabled {
		return nil, nil
	}

	p.Print("Thresholds are derived from the size of your installation.")

	for {
		peak, err := p.Float("Peak power of the installation in watts", 0)
		if err != nil {
			return nil, err
		}

		ramp, err := DerivePowerRamp(peak)
		if err != nil {
			p.Print("  Please enter the peak power as a positive number of watts.")
			continue
		}

		p.Print("  Derived %d thresholds, the brightest at %v W.", len(ramp), ramp[0].Min)

		return ramp, nil
	}
}

// askHomeAssistant collects the Home Assistant connection and the entities to display.
func askHomeAssistant(ctx context.Context, p *Prompter, answers *Answers, opts Options, states StatesFunc) error {
	p.Section("Home Assistant")
	p.Print("Use an IP address if a VPN keeps .local names from resolving.")

	url, err := p.Text("Base URL", "http://homeassistant.local:8123")
	if err != nil {
		return err
	}
	answers.HomeAssistant.URL = url

	tokenFile, err := askToken(p, opts)
	if err != nil {
		return err
	}
	answers.HomeAssistant.TokenFile = tokenFile

	token, err := readTokenFile(tokenFile)
	if err != nil {
		p.Print("  Could not read the token file: %v", err)
	}

	discovered, err := discover(ctx, p, states, url, token)
	if err != nil {
		p.Print("  Entity discovery failed: %v", err)
		p.Print("  Falling back to entering entity IDs by hand.")
	}

	p.Section("Menu bar title")
	title, err := askItems(p, discovered, answers.EmojiEnabled, maxTitleItems, false)
	if err != nil {
		return err
	}
	if len(title) == 0 {
		return fmt.Errorf("the menu bar title needs at least one value")
	}
	answers.HomeAssistant.Title = title

	p.Section("Dropdown")
	menu, err := askItems(p, discovered, answers.EmojiEnabled, 0, true)
	if err != nil {
		return err
	}
	answers.HomeAssistant.Menu = menu

	return nil
}

// askToken asks where the access token lives, storing an entered token in its own file.
func askToken(p *Prompter, opts Options) (string, error) {
	choice, err := p.Choose("Long-lived access token", []string{
		"Read it from a file",
		"Enter it now (stored separately, not in the configuration)",
	}, 0)
	if err != nil {
		return "", err
	}

	if choice == 0 {
		return p.Text("Token file", "~/.homeassistant")
	}

	token, err := p.Required("Token")
	if err != nil {
		return "", err
	}

	path := opts.TokenPath
	if path == "" {
		path, err = DefaultTokenPath()
		if err != nil {
			return "", err
		}
	}

	if err := WriteToken(path, token); err != nil {
		return "", err
	}

	p.Print("  Stored token %s in %s with owner-only permissions.", MaskToken(token), path)

	return path, nil
}

// discover fetches the entity list, reporting how many entities were found.
func discover(ctx context.Context, p *Prompter, states StatesFunc, url, token string) ([]hass.State, error) {
	if token == "" {
		return nil, fmt.Errorf("no token available")
	}

	ctx, cancel := context.WithTimeout(ctx, discoverTimeout)
	defer cancel()

	found, err := states(ctx, url, token)
	if err != nil {
		return nil, err
	}

	p.Print("  Found %d entities.", len(found))

	return found, nil
}

// askItems collects display items, either by searching discovered entities or by asking
// for entity IDs directly when discovery did not work. max limits the selection, zero
// means unlimited. withLabels asks for a label, which only the dropdown needs.
func askItems(p *Prompter, discovered []hass.State, emoji bool, max int, withLabels bool) ([]ItemAnswer, error) {
	if len(discovered) == 0 {
		return askItemsManually(p, emoji, max, withLabels)
	}

	for {
		query, err := p.Text("Search entities (empty lists all)", "")
		if err != nil {
			return nil, err
		}

		candidates := FilterEntities(discovered, query)
		if len(candidates) == 0 {
			p.Print("  Nothing matched %q.", query)
			continue
		}
		if len(candidates) > MaxCandidates {
			p.Print("  %d matches, showing the first %d — narrow the search to see others.",
				len(candidates), MaxCandidates)
			candidates = candidates[:MaxCandidates]
		}

		chosen, err := p.MultiChoose("Select", CandidateLines(candidates))
		if err != nil {
			return nil, err
		}
		if len(chosen) == 0 {
			return nil, nil
		}
		if max > 0 && len(chosen) > max {
			p.Print("  Please select at most %d values.", max)
			continue
		}

		items := make([]ItemAnswer, 0, len(chosen))
		for _, index := range chosen {
			item, err := askItemDetails(p, candidates[index], emoji, withLabels)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}

		return items, nil
	}
}

// askItemDetails asks for the format and label of a selected entity, offering suggestions
// derived from its unit so the answer is usually a single Enter.
func askItemDetails(p *Prompter, candidate Candidate, emoji, withLabel bool) (ItemAnswer, error) {
	item := ItemAnswer{Entity: candidate.EntityID}

	format, err := p.Text(fmt.Sprintf("Format for %s (empty for the raw value)", candidate.EntityID),
		SuggestFormat(candidate.Unit, candidate.State))
	if err != nil {
		return item, err
	}
	item.Format = format

	if withLabel {
		label, err := p.Text("Label", candidate.Name)
		if err != nil {
			return item, err
		}
		item.Label = label
	}

	if emoji {
		item.Ramp = SuggestRamp(candidate.Unit)
		if item.Ramp != "" {
			p.Print("  Using the %q emoji ramp.", item.Ramp)
		}
	}

	return item, nil
}

// askItemsManually collects entity IDs without discovery.
func askItemsManually(p *Prompter, emoji bool, max int, withLabels bool) ([]ItemAnswer, error) {
	var items []ItemAnswer

	for max == 0 || len(items) < max {
		entity, err := p.Text("Entity ID (empty when done)", "")
		if err != nil {
			return nil, err
		}
		if entity == "" {
			return items, nil
		}

		item := ItemAnswer{Entity: entity}

		format, err := p.Text("Format (empty for the raw value)", "")
		if err != nil {
			return nil, err
		}
		item.Format = format

		if withLabels {
			label, err := p.Text("Label", entity)
			if err != nil {
				return nil, err
			}
			item.Label = label
		}

		if emoji {
			ramp, err := p.Text(fmt.Sprintf("Emoji ramp (empty for none, %q for power)", PowerRampName), "")
			if err != nil {
				return nil, err
			}
			item.Ramp = ramp
		}

		items = append(items, item)
	}

	return items, nil
}

// askScrape collects the status page connection and the patterns to extract.
func askScrape(p *Prompter, answers *Answers) error {
	p.Section("HTML status page")

	options := append(PresetNames(), "Enter my own patterns")
	choice, err := p.Choose("Which device", options, 0)
	if err != nil {
		return err
	}

	custom := choice == len(options)-1
	var preset Preset
	if !custom {
		preset = Presets()[choice]
		p.Print("  Example URL: %s", preset.URLHint)
	}

	url, err := p.Required("Status page URL")
	if err != nil {
		return err
	}
	answers.Scrape.URL = url

	username, err := p.Text("Username", "admin")
	if err != nil {
		return err
	}
	answers.Scrape.Username = username

	password, err := p.Text("Password", "admin")
	if err != nil {
		return err
	}
	answers.Scrape.Password = password

	if !custom {
		answers.Scrape.Title = presetItems(preset.Title, answers.EmojiEnabled)
		answers.Scrape.Menu = presetItems(preset.Menu, answers.EmojiEnabled)

		return nil
	}

	p.Section("Menu bar title")
	title, err := askPatterns(p, answers.EmojiEnabled, maxTitleItems)
	if err != nil {
		return err
	}
	if len(title) == 0 {
		return fmt.Errorf("the menu bar title needs at least one value")
	}
	answers.Scrape.Title = title

	p.Section("Dropdown")
	menu, err := askPatterns(p, answers.EmojiEnabled, 0)
	if err != nil {
		return err
	}
	answers.Scrape.Menu = menu

	return nil
}

// presetItems converts preset items into answers, dropping ramps when emoji are off.
func presetItems(items []PresetItem, emoji bool) []ItemAnswer {
	out := make([]ItemAnswer, 0, len(items))

	for _, item := range items {
		answer := ItemAnswer{
			Label:   item.Label,
			Pattern: item.Pattern,
			Format:  item.Format,
		}
		if emoji {
			answer.Ramp = item.Ramp
		}
		out = append(out, answer)
	}

	return out
}

// askPatterns collects regular expressions for the scrape source, validating each one
// immediately so a typo surfaces here rather than at the next poll.
func askPatterns(p *Prompter, emoji bool, max int) ([]ItemAnswer, error) {
	var items []ItemAnswer

	for max == 0 || len(items) < max {
		pattern, err := p.Text("Pattern with one capture group (empty when done)", "")
		if err != nil {
			return nil, err
		}
		if pattern == "" {
			return items, nil
		}

		re, err := regexp.Compile(pattern)
		if err != nil {
			p.Print("  That is not a valid regular expression: %v", err)
			continue
		}
		if re.NumSubexp() < 1 {
			p.Print("  The pattern needs a capture group, for example: value = \"([^\"]+)\"")
			continue
		}

		item := ItemAnswer{Pattern: pattern}

		label, err := p.Text("Label", "")
		if err != nil {
			return nil, err
		}
		item.Label = label

		format, err := p.Text("Format (empty for the raw value)", "")
		if err != nil {
			return nil, err
		}
		item.Format = format

		if emoji {
			ramp, err := p.Text(fmt.Sprintf("Emoji ramp (empty for none, %q for power)", PowerRampName), "")
			if err != nil {
				return nil, err
			}
			item.Ramp = ramp
		}

		items = append(items, item)
	}

	return items, nil
}

// collectRamps returns only the ramps the chosen items actually reference, so the
// generated configuration has no unused sections and no dangling references.
func collectRamps(answers Answers, powerRamp display.Ramp) []NamedRamp {
	if !answers.EmojiEnabled {
		return nil
	}

	referenced := map[string]bool{}
	for _, item := range allItems(answers) {
		if item.Ramp != "" {
			referenced[item.Ramp] = true
		}
	}

	var ramps []NamedRamp
	if referenced[PowerRampName] && len(powerRamp) > 0 {
		ramps = append(ramps, NamedRamp{Name: PowerRampName, Ramp: powerRamp})
	}
	if referenced[BatteryRampName] {
		ramps = append(ramps, NamedRamp{Name: BatteryRampName, Ramp: BatteryRamp()})
	}

	return ramps
}

// readTokenFile reads a token from a path that may start with ~.
func readTokenFile(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/"))
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(content)), nil
}

// allItems returns the title and menu items of the chosen source.
func allItems(answers Answers) []ItemAnswer {
	if answers.Source == SourceHomeAssistant {
		return append(append([]ItemAnswer{}, answers.HomeAssistant.Title...), answers.HomeAssistant.Menu...)
	}

	return append(append([]ItemAnswer{}, answers.Scrape.Title...), answers.Scrape.Menu...)
}

// finish shows the configuration and either prints or writes it.
func finish(p *Prompter, rendered string, opts Options) error {
	p.Section("Configuration")
	p.Print("%s", rendered)

	if opts.Print {
		return nil
	}

	path := opts.ConfigPath
	if path == "" {
		var err error
		path, err = DefaultConfigPath()
		if err != nil {
			return err
		}
	}

	write, err := p.Confirm(fmt.Sprintf("Write this to %s", path), true)
	if err != nil {
		return err
	}
	if !write {
		p.Print("Nothing was written.")
		return nil
	}

	if err := WriteConfig(path, rendered, opts.Force); err != nil {
		return err
	}

	p.Print("Wrote %s. Start solarmac to see it in the menu bar.", path)

	return nil
}

// liveStates is the production entity discovery, talking to a real instance.
func liveStates(ctx context.Context, baseURL, token string) ([]hass.State, error) {
	return hass.New(baseURL, token).States(ctx)
}
