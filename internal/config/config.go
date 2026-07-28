// Package config handles loading and parsing application configuration from YAML files.
// Configuration is read from ./config.yaml, $XDG_CONFIG_HOME/solarmac/config.yaml or the
// deprecated ~/.solarmac/config.yaml, in that order.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.domanski.cloud/solarmac/internal/display"

	"github.com/spf13/viper"
)

// defaultUpdateTimeSec is the polling interval used when none is configured.
const defaultUpdateTimeSec = 5

// setupHint points at the wizard, which is the shortest path out of a broken or
// incomplete configuration.
const setupHint = `run "solarmac setup" to generate one`

// Config holds the application configuration.
type Config struct {
	Path          string         // File the configuration was read from
	UpdateTimeSec time.Duration  // Polling interval
	Emoji         Emoji          // Emoji output settings and named ramps
	HomeAssistant *HomeAssistant // Home Assistant source, nil when not configured
	Scrape        *Scrape        // HTML scraping source, nil when not configured
}

// Emoji configures emoji output.
type Emoji struct {
	// Enabled switches emoji output on or off globally. Defaults to true.
	Enabled bool
	// Ramps holds the named ramps referenced by an item's ramp field.
	// Names are lower-cased, because Viper lower-cases configuration keys.
	Ramps map[string]display.Ramp
}

// Transport selects how values are read from Home Assistant.
type Transport string

// The available transports.
const (
	// TransportWebSocket subscribes to state changes and is the default.
	TransportWebSocket Transport = "websocket"
	// TransportREST polls each entity. It exists as a fallback should the subscription
	// misbehave on a given setup.
	TransportREST Transport = "rest"
)

// HomeAssistant configures the Home Assistant source.
type HomeAssistant struct {
	URL       string    // Base URL, for example http://192.168.13.10:8123
	Token     string    // Long-lived access token, possibly read from TokenFile
	Transport Transport // How values are read; defaults to websocket
	Title     []Item    // Items shown in the menu bar title
	Menu      []Item    // Items shown in the dropdown
}

// Scrape configures the HTML scraping source.
type Scrape struct {
	URL      string // Status page URL
	Username string // Basic auth username
	Password string // Basic auth password
	Title    []Item // Items shown in the menu bar title
	Menu     []Item // Items shown in the dropdown
}

// Item is one value to display. Entity locates it in Home Assistant, Pattern locates it
// on a status page; which one applies follows from the section the item appears in.
type Item struct {
	display.Style `mapstructure:",squash"`

	Entity  string `mapstructure:"entity"`
	Pattern string `mapstructure:"pattern"`

	// Regexp is Pattern compiled at load time, so a broken expression fails at startup
	// rather than at the next poll.
	Regexp *regexp.Regexp `mapstructure:"-"`
}

// rawEmoji mirrors the emoji section as written in YAML.
type rawEmoji struct {
	Enabled *bool                `mapstructure:"enabled"`
	Ramps   map[string][]rawStep `mapstructure:"ramps"`
}

// rawStep mirrors a single ramp step as written in YAML.
type rawStep struct {
	Min   float64 `mapstructure:"min"`
	Emoji string  `mapstructure:"emoji"`
}

// rawHomeAssistant mirrors the homeassistant section as written in YAML.
type rawHomeAssistant struct {
	URL       string `mapstructure:"url"`
	Token     string `mapstructure:"token"`
	TokenFile string `mapstructure:"token_file"`
	Transport string `mapstructure:"transport"`
	Title     []Item `mapstructure:"title"`
	Menu      []Item `mapstructure:"menu"`
}

// Renderer returns a display renderer configured with the loaded ramps.
func (c *Config) Renderer() display.Renderer {
	return display.Renderer{
		Ramps:   c.Emoji.Ramps,
		Enabled: c.Emoji.Enabled,
	}
}

// UsesHomeAssistant reports whether values come from Home Assistant.
// Home Assistant takes precedence, so a scrape section may stay in place as a fallback.
func (c *Config) UsesHomeAssistant() bool {
	return c.HomeAssistant != nil
}

// UsesScrape reports whether values are scraped from a status page.
func (c *Config) UsesScrape() bool {
	return c.HomeAssistant == nil && c.Scrape != nil
}

// appDir is the per-application directory name used below the configuration base.
const appDir = "solarmac"

// ConfigDir returns the directory the configuration is expected in:
// $XDG_CONFIG_HOME/solarmac, or ~/.config/solarmac when that variable is unset, which
// it usually is on macOS. os.UserConfigDir is deliberately not used: on macOS it points
// at ~/Library/Application Support, and this configuration is meant to be edited by hand.
func ConfigDir() (string, error) {
	if base := os.Getenv("XDG_CONFIG_HOME"); base != "" {
		return filepath.Join(base, appDir), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}

	return filepath.Join(home, ".config", appDir), nil
}

// LegacyConfigDir returns ~/.solarmac, where earlier versions kept the configuration.
// It is still searched so an existing installation keeps working.
func LegacyConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}

	return filepath.Join(home, "."+appDir), nil
}

// searchDirs returns the directories searched for a configuration, in order of priority.
// The working directory comes first so a local file can override the installed one during
// development, which is otherwise a confusing thing to debug.
func searchDirs() []string {
	dirs := []string{"."}

	if dir, err := ConfigDir(); err == nil {
		dirs = append(dirs, dir)
	}
	if dir, err := LegacyConfigDir(); err == nil {
		dirs = append(dirs, dir)
	}

	return dirs
}

// FromLegacyPath reports whether the configuration was read from the deprecated
// ~/.solarmac. Callers use it to point the user at the current location.
func (c *Config) FromLegacyPath() bool {
	if c.Path == "" {
		return false
	}

	legacy, err := LegacyConfigDir()
	if err != nil {
		return false
	}

	abs, err := filepath.Abs(c.Path)
	if err != nil {
		return false
	}

	return filepath.Dir(abs) == legacy
}

// Load reads configuration from the working directory, $XDG_CONFIG_HOME/solarmac or
// ~/.solarmac, in that order. If configPath is provided, it reads from that location
// instead. Returns an error if the config file cannot be read, parsed or validated.
func Load(configPath ...string) (*Config, error) {
	vp := viper.New()

	vp.SetConfigName("config")
	vp.SetConfigType("yaml")

	if len(configPath) > 0 && configPath[0] != "" {
		vp.SetConfigFile(configPath[0])
	} else {
		for _, dir := range searchDirs() {
			vp.AddConfigPath(dir)
		}
	}

	vp.SetDefault("update_time_s", defaultUpdateTimeSec)

	if err := vp.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	cfg := &Config{
		Path:          vp.ConfigFileUsed(),
		UpdateTimeSec: time.Duration(vp.GetInt("update_time_s")) * time.Second,
	}

	emoji, err := loadEmoji(vp)
	if err != nil {
		return nil, err
	}
	cfg.Emoji = emoji

	if cfg.HomeAssistant, err = loadHomeAssistant(vp); err != nil {
		return nil, err
	}
	if cfg.Scrape, err = loadScrape(vp); err != nil {
		return nil, err
	}

	if err := cfg.validate(vp); err != nil {
		return nil, err
	}

	return cfg, nil
}

// loadEmoji parses and validates the emoji section.
func loadEmoji(vp *viper.Viper) (Emoji, error) {
	emoji := Emoji{Enabled: true, Ramps: map[string]display.Ramp{}}

	if !vp.IsSet("emoji") {
		return emoji, nil
	}

	var raw rawEmoji
	if err := vp.UnmarshalKey("emoji", &raw); err != nil {
		return emoji, fmt.Errorf("invalid emoji section: %w", err)
	}

	if raw.Enabled != nil {
		emoji.Enabled = *raw.Enabled
	}

	for name, steps := range raw.Ramps {
		ramp, err := buildRamp(name, steps)
		if err != nil {
			return emoji, err
		}
		emoji.Ramps[rampKey(name)] = ramp
	}

	return emoji, nil
}

// buildRamp converts raw steps into a ramp, rejecting empty ramps, steps without an
// emoji and duplicate thresholds. A duplicate threshold makes the winning step depend
// on map iteration order, so it is a configuration error rather than a warning.
func buildRamp(name string, steps []rawStep) (display.Ramp, error) {
	if len(steps) == 0 {
		return nil, fmt.Errorf("emoji ramp %q has no steps", name)
	}

	ramp := make(display.Ramp, 0, len(steps))
	seen := make(map[float64]bool, len(steps))

	for _, step := range steps {
		if step.Emoji == "" {
			return nil, fmt.Errorf("emoji ramp %q has a step at min %v without an emoji", name, step.Min)
		}
		if seen[step.Min] {
			return nil, fmt.Errorf("emoji ramp %q has duplicate steps at min %v", name, step.Min)
		}
		seen[step.Min] = true

		ramp = append(ramp, display.Step{Min: step.Min, Emoji: step.Emoji})
	}

	return ramp, nil
}

// loadHomeAssistant parses the homeassistant section, returning nil when it is absent.
func loadHomeAssistant(vp *viper.Viper) (*HomeAssistant, error) {
	if !vp.IsSet("homeassistant") {
		return nil, nil
	}

	var raw rawHomeAssistant
	if err := vp.UnmarshalKey("homeassistant", &raw); err != nil {
		return nil, fmt.Errorf("invalid homeassistant section: %w", err)
	}

	token, err := resolveToken(raw.Token, raw.TokenFile)
	if err != nil {
		return nil, err
	}

	transport, err := resolveTransport(raw.Transport)
	if err != nil {
		return nil, err
	}

	return &HomeAssistant{
		URL:       raw.URL,
		Token:     token,
		Transport: transport,
		Title:     normaliseItems(raw.Title),
		Menu:      normaliseItems(raw.Menu),
	}, nil
}

// loadScrape parses the scrape section, returning nil when it is absent.
func loadScrape(vp *viper.Viper) (*Scrape, error) {
	if !vp.IsSet("scrape") {
		return nil, nil
	}

	var raw Scrape
	if err := vp.UnmarshalKey("scrape", &raw); err != nil {
		return nil, fmt.Errorf("invalid scrape section: %w", err)
	}

	raw.Title = normaliseItems(raw.Title)
	raw.Menu = normaliseItems(raw.Menu)

	return &raw, nil
}

// resolveTransport validates the transport, defaulting to the subscription. An unknown
// value is rejected rather than silently falling back, since a typo would otherwise turn
// into a performance question nobody thinks to ask.
func resolveTransport(name string) (Transport, error) {
	switch Transport(strings.ToLower(strings.TrimSpace(name))) {
	case "":
		return TransportWebSocket, nil
	case TransportWebSocket:
		return TransportWebSocket, nil
	case TransportREST:
		return TransportREST, nil
	default:
		return "", fmt.Errorf("unknown homeassistant.transport %q, use %q or %q",
			name, TransportWebSocket, TransportREST)
	}
}

// resolveToken returns the access token from either the inline value or the token file.
// Exactly one of the two must be set; keeping the token in a separate file avoids
// having a long-lived credential inside a configuration file that gets shared or copied.
func resolveToken(token, tokenFile string) (string, error) {
	switch {
	case token != "" && tokenFile != "":
		return "", fmt.Errorf("set either homeassistant.token or homeassistant.token_file, not both")
	case token != "":
		return token, nil
	case tokenFile == "":
		return "", fmt.Errorf("homeassistant needs an access token: set token or token_file")
	}

	path, err := expandHome(tokenFile)
	if err != nil {
		return "", fmt.Errorf("homeassistant.token_file %q: %w", tokenFile, err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("homeassistant.token_file %q: %w", tokenFile, err)
	}

	trimmed := strings.TrimSpace(string(content))
	if trimmed == "" {
		return "", fmt.Errorf("token file %q is empty", tokenFile)
	}

	return trimmed, nil
}

// expandHome resolves a leading ~ to the current user's home directory.
func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/")), nil
}

// normaliseItems lower-cases ramp references so they match the ramp keys, which Viper
// has already lower-cased.
func normaliseItems(items []Item) []Item {
	for i := range items {
		items[i].Ramp = rampKey(items[i].Ramp)
	}
	return items
}

// rampKey normalises a ramp name for lookup.
func rampKey(name string) string {
	return strings.ToLower(name)
}

// validate checks the assembled configuration for internal consistency.
func (c *Config) validate(vp *viper.Viper) error {
	if c.UpdateTimeSec <= 0 {
		return fmt.Errorf("update_time_s must be positive")
	}

	if err := c.rejectLegacyKeys(vp); err != nil {
		return err
	}

	if c.HomeAssistant == nil && c.Scrape == nil {
		return fmt.Errorf(`no data source configured: add a "homeassistant" or "scrape" section (%s)`, setupHint)
	}

	if c.HomeAssistant != nil {
		if err := c.validateHomeAssistant(); err != nil {
			return err
		}
	}
	if c.Scrape != nil {
		if err := c.validateScrape(); err != nil {
			return err
		}
	}

	return nil
}

// rejectLegacyKeys reports configurations written for the previous flat layout. Silently
// ignoring them would leave the menu bar empty with no hint as to why.
func (c *Config) rejectLegacyKeys(vp *viper.Viper) error {
	for _, key := range []string{"url", "username", "password"} {
		if vp.IsSet(key) {
			return fmt.Errorf(`%q at the top level is no longer supported: move it into a "scrape" section (%s)`, key, setupHint)
		}
	}

	return nil
}

// validateHomeAssistant checks the Home Assistant section.
func (c *Config) validateHomeAssistant() error {
	ha := c.HomeAssistant

	if ha.URL == "" {
		return fmt.Errorf("homeassistant.url is required")
	}
	if len(ha.Title) == 0 {
		return fmt.Errorf("homeassistant.title needs at least one item")
	}

	for i := range ha.Title {
		if err := c.validateItem(&ha.Title[i], sourceHomeAssistant, false); err != nil {
			return fmt.Errorf("homeassistant.title[%d]: %w", i, err)
		}
	}
	for i := range ha.Menu {
		if err := c.validateItem(&ha.Menu[i], sourceHomeAssistant, false); err != nil {
			return fmt.Errorf("homeassistant.menu[%d]: %w", i, err)
		}
	}

	return nil
}

// validateScrape checks the scrape section and compiles its patterns.
func (c *Config) validateScrape() error {
	s := c.Scrape

	if s.URL == "" {
		return fmt.Errorf("scrape.url is required")
	}
	if len(s.Title) == 0 {
		return fmt.Errorf("scrape.title needs at least one item")
	}

	for i := range s.Title {
		if err := c.validateItem(&s.Title[i], sourceScrape, false); err != nil {
			return fmt.Errorf("scrape.title[%d]: %w", i, err)
		}
	}
	for i := range s.Menu {
		// A status page carries no names, so a dropdown row needs a label of its own.
		if err := c.validateItem(&s.Menu[i], sourceScrape, true); err != nil {
			return fmt.Errorf("scrape.menu[%d]: %w", i, err)
		}
	}

	return nil
}

// sourceKind distinguishes how an item locates its value.
type sourceKind int

const (
	sourceHomeAssistant sourceKind = iota
	sourceScrape
)

// validateItem checks one display item and compiles its pattern when scraping.
func (c *Config) validateItem(item *Item, kind sourceKind, labelRequired bool) error {
	switch kind {
	case sourceHomeAssistant:
		if item.Entity == "" {
			return fmt.Errorf("entity is required")
		}
		if item.Pattern != "" {
			return fmt.Errorf("pattern does not apply to a home assistant item")
		}

	case sourceScrape:
		if item.Pattern == "" {
			return fmt.Errorf("pattern is required")
		}
		if item.Entity != "" {
			return fmt.Errorf("entity does not apply to a scrape item")
		}

		re, err := regexp.Compile(item.Pattern)
		if err != nil {
			return fmt.Errorf("pattern %q does not compile: %w", item.Pattern, err)
		}
		if re.NumSubexp() < 1 {
			return fmt.Errorf(`pattern %q needs a capture group, for example: value = "([^"]+)"`, item.Pattern)
		}
		item.Regexp = re
	}

	if labelRequired && item.Label == "" {
		return fmt.Errorf("label is required")
	}
	if item.Format != "" && !display.Renderable(item.Format) {
		return fmt.Errorf("format %q needs exactly one float or string verb such as %%.0f or %%s", item.Format)
	}
	if item.Scale != 0 && !display.Scalable(item.Format) {
		// Without a numeric verb the raw state is shown and the factor would vanish.
		return fmt.Errorf("scale needs a numeric format such as %%.2f, got %q", item.Format)
	}
	if item.Ramp != "" {
		if _, ok := c.Emoji.Ramps[item.Ramp]; !ok {
			return fmt.Errorf("unknown emoji ramp %q", item.Ramp)
		}
	}

	return nil
}
