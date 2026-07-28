package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfig writes content to a temporary config file and returns its path.
func writeConfig(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

// loadString loads a configuration from an inline YAML document.
func loadString(t *testing.T, content string) (*Config, error) {
	t.Helper()
	return Load(writeConfig(t, content))
}

// mustLoad loads a configuration and fails the test on error.
func mustLoad(t *testing.T, content string) *Config {
	t.Helper()

	cfg, err := loadString(t, content)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	return cfg
}

// wantError loads a configuration, requires failure, and checks the message.
func wantError(t *testing.T, content, substr string) {
	t.Helper()

	_, err := loadString(t, content)
	if err == nil {
		t.Fatalf("expected an error mentioning %q, got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Errorf("error = %q, want it to mention %q", err, substr)
	}
}

const haConfig = `
update_time_s: 10

emoji:
  enabled: true
  ramps:
    pv:
      - { min: 100, emoji: "☁️" }
      - { min: 12000, emoji: "☀️" }
      - { min: 0, emoji: "🌚" }
    soc:
      - { min: 80, emoji: "🟩" }
      - { min: 0, emoji: "🟥" }

homeassistant:
  url: "http://192.168.13.10:8123"
  token: "long-lived-token"
  title:
    - entity: sensor.haustechnik_pv_produktion
      format: "%.0f W"
      ramp: pv
    - entity: sensor.haustechnik_pv_ertrag_heute
      format: "%.1f kWh"
  menu:
    - entity: sensor.haustechnik_batterie_ladezustand
      label: "Batterie"
      format: "%.0f %%"
      ramp: soc
    - entity: sensor.haustechnik_wechselrichter_master_status
      label: "Status"
`

// minimalScrape is the smallest valid scrape section, used by tests that care about
// other parts of the configuration but still need a source.
const minimalScrape = `
scrape:
  url: "http://192.168.1.100/status.html"
  title:
    - pattern: 'var webdata_now_p = "([^"]+)";'
      format: "%.0f W"
`

func TestLoadHomeAssistant(t *testing.T) {
	cfg := mustLoad(t, haConfig)

	ha := cfg.HomeAssistant
	if ha == nil {
		t.Fatal("HomeAssistant is nil")
	}
	if ha.URL != "http://192.168.13.10:8123" {
		t.Errorf("URL = %q", ha.URL)
	}
	if ha.Token != "long-lived-token" {
		t.Errorf("Token = %q", ha.Token)
	}

	if len(ha.Title) != 2 {
		t.Fatalf("len(Title) = %d, want 2", len(ha.Title))
	}
	first := ha.Title[0]
	if first.Entity != "sensor.haustechnik_pv_produktion" {
		t.Errorf("Title[0].Entity = %q", first.Entity)
	}
	if first.Format != "%.0f W" {
		t.Errorf("Title[0].Format = %q", first.Format)
	}
	if first.Ramp != "pv" {
		t.Errorf("Title[0].Ramp = %q", first.Ramp)
	}

	if len(ha.Menu) != 2 {
		t.Fatalf("len(Menu) = %d, want 2", len(ha.Menu))
	}
	if ha.Menu[0].Label != "Batterie" {
		t.Errorf("Menu[0].Label = %q", ha.Menu[0].Label)
	}
	if ha.Menu[1].Format != "" {
		t.Errorf("Menu[1].Format = %q, want empty", ha.Menu[1].Format)
	}
}

func TestLoadRamps(t *testing.T) {
	cfg := mustLoad(t, haConfig)

	renderer := cfg.Renderer()
	if !renderer.Enabled {
		t.Error("Renderer().Enabled = false, want true")
	}

	pv, ok := renderer.Ramps["pv"]
	if !ok {
		t.Fatalf("ramp pv missing, have %v", renderer.Ramps)
	}
	if len(pv) != 3 {
		t.Fatalf("len(pv) = %d, want 3", len(pv))
	}

	// Order in YAML is irrelevant; the highest matching step must win.
	if got := pv.Emoji(14038); got != "☀️" {
		t.Errorf("pv.Emoji(14038) = %q, want ☀️", got)
	}
	if got := renderer.Ramps["soc"].Emoji(100); got != "🟩" {
		t.Errorf("soc.Emoji(100) = %q, want 🟩", got)
	}
}

func TestEmojiEnabledDefaultsToTrue(t *testing.T) {
	cfg := mustLoad(t, minimalScrape)

	if !cfg.Renderer().Enabled {
		t.Error("emoji should default to enabled when the section is absent")
	}
}

func TestEmojiCanBeDisabled(t *testing.T) {
	cfg := mustLoad(t, `
emoji:
  enabled: false
  ramps:
    pv:
      - { min: 0, emoji: "🌚" }
`+minimalScrape)

	if cfg.Renderer().Enabled {
		t.Error("emoji.enabled: false must disable emoji output")
	}
	if len(cfg.Renderer().Ramps) != 1 {
		t.Error("ramps must still be parsed when emoji output is disabled")
	}
}

func TestRampNamesAreCaseInsensitive(t *testing.T) {
	cfg := mustLoad(t, `
emoji:
  ramps:
    PV:
      - { min: 0, emoji: "🌚" }
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
      ramp: Pv
`)

	renderer := cfg.Renderer()
	style := cfg.HomeAssistant.Title[0].Style
	if got := renderer.Render(style, "5", ""); got != "🌚 5 W" {
		t.Errorf("Render = %q, want the ramp to resolve regardless of case", got)
	}
}

func TestLoadTokenFile(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenPath, []byte("  file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := mustLoad(t, `
homeassistant:
  url: "http://ha:8123"
  token_file: "`+tokenPath+`"
  title:
    - entity: sensor.x
      format: "%.0f W"
`)

	if cfg.HomeAssistant.Token != "file-token" {
		t.Errorf("Token = %q, want the trimmed file contents", cfg.HomeAssistant.Token)
	}
}

func TestLoadTokenFileExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	if err := os.WriteFile(filepath.Join(home, ".homeassistant"), []byte("home-token"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := mustLoad(t, `
homeassistant:
  url: "http://ha:8123"
  token_file: "~/.homeassistant"
  title:
    - entity: sensor.x
      format: "%.0f W"
`)

	if cfg.HomeAssistant.Token != "home-token" {
		t.Errorf("Token = %q, want the token from the expanded path", cfg.HomeAssistant.Token)
	}
}

func TestValidationErrors(t *testing.T) {
	tokenDir := t.TempDir()
	emptyToken := filepath.Join(tokenDir, "empty")
	if err := os.WriteFile(emptyToken, []byte("   \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		config string
		substr string
	}{
		{
			name:   "no source at all",
			config: "update_time_s: 5\n",
			substr: "solarmac setup",
		},
		{
			name:   "non positive interval",
			config: "update_time_s: 0\n" + minimalScrape,
			substr: "update_time_s",
		},
		{
			name: "home assistant without url",
			config: `
homeassistant:
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "homeassistant.url",
		},
		{
			name: "home assistant without title items",
			config: `
homeassistant:
  url: "http://ha:8123"
  token: "t"
`,
			substr: "homeassistant.title",
		},
		{
			name: "item without entity",
			config: `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - format: "%.0f W"
`,
			substr: "entity",
		},
		{
			name: "format without a usable verb",
			config: `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%d W"
`,
			substr: "format",
		},
		{
			name: "unknown ramp name",
			config: `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
      ramp: nope
`,
			substr: "nope",
		},
		{
			name: "empty ramp",
			config: `
emoji:
  ramps:
    pv: []
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "pv",
		},
		{
			name: "step without emoji",
			config: `
emoji:
  ramps:
    pv:
      - { min: 0 }
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "emoji",
		},
		{
			name: "duplicate thresholds",
			config: `
emoji:
  ramps:
    pv:
      - { min: 100, emoji: "☀️" }
      - { min: 100, emoji: "🌚" }
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "duplicate",
		},
		{
			name: "both token and token_file",
			config: `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  token_file: "/tmp/whatever"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "token_file",
		},
		{
			name: "no token at all",
			config: `
homeassistant:
  url: "http://ha:8123"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "token",
		},
		{
			name: "token file missing",
			config: `
homeassistant:
  url: "http://ha:8123"
  token_file: "/nonexistent/path/token"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "token_file",
		},
		{
			name: "token file empty",
			config: `
homeassistant:
  url: "http://ha:8123"
  token_file: "` + emptyToken + `"
  title:
    - entity: sensor.x
      format: "%.0f W"
`,
			substr: "empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantError(t, tt.config, tt.substr)
		})
	}
}

func TestHomeAssistantWinsOverScrape(t *testing.T) {
	cfg := mustLoad(t, `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
`+minimalScrape)

	if cfg.HomeAssistant == nil {
		t.Fatal("HomeAssistant is nil")
	}
	if cfg.Scrape == nil {
		t.Fatal("Scrape is nil; the section should stay available as a fallback")
	}
	if !cfg.UsesHomeAssistant() {
		t.Error("UsesHomeAssistant() = false, want true when both sources are present")
	}
	if cfg.UsesScrape() {
		t.Error("UsesScrape() = true, want false while Home Assistant is configured")
	}
}

func TestLegacyFlatKeysAreRejected(t *testing.T) {
	// The previous layout carried no patterns, so silently accepting it would leave the
	// menu bar empty with no explanation.
	for _, key := range []string{"url", "username", "password"} {
		t.Run(key, func(t *testing.T) {
			wantError(t, key+": \"value\"\n", "solarmac setup")
		})
	}
}

func TestLoadScrape(t *testing.T) {
	cfg := mustLoad(t, `
update_time_s: 5

emoji:
  ramps:
    pv:
      - { min: 500, emoji: "☀️" }
      - { min: 0, emoji: "🌚" }

scrape:
  url: "http://192.168.1.100/status.html"
  username: "admin"
  password: "secret"
  title:
    - pattern: 'var webdata_now_p = "([^"]+)";'
      format: "%.0f W"
      ramp: pv
    - pattern: 'var webdata_today_e = "([^"]+)";'
      format: "%.1f kWh"
  menu:
    - label: "Total yield"
      pattern: 'var webdata_total_e = "([^"]+)";'
      format: "%.1f kWh"
`)

	if !cfg.UsesScrape() {
		t.Fatal("UsesScrape() = false, want true")
	}
	if cfg.UsesHomeAssistant() {
		t.Error("UsesHomeAssistant() = true, want false")
	}

	s := cfg.Scrape
	if s.URL != "http://192.168.1.100/status.html" {
		t.Errorf("URL = %q", s.URL)
	}
	if s.Username != "admin" || s.Password != "secret" {
		t.Errorf("credentials = %q/%q", s.Username, s.Password)
	}
	if len(s.Title) != 2 || len(s.Menu) != 1 {
		t.Fatalf("len(Title) = %d, len(Menu) = %d, want 2 and 1", len(s.Title), len(s.Menu))
	}

	// Patterns are compiled at load time, so a typo cannot survive until the next poll.
	if s.Title[0].Regexp == nil {
		t.Fatal("Title[0].Regexp is nil, want the compiled pattern")
	}
	if got := s.Title[0].Regexp.FindStringSubmatch(`var webdata_now_p = "1234.5";`); len(got) < 2 || got[1] != "1234.5" {
		t.Errorf("compiled pattern does not match the status page: %v", got)
	}
	if s.Menu[0].Label != "Total yield" {
		t.Errorf("Menu[0].Label = %q", s.Menu[0].Label)
	}
}

func TestScrapeValidationErrors(t *testing.T) {
	tests := []struct {
		name   string
		config string
		substr string
	}{
		{
			name: "no url",
			config: `
scrape:
  title:
    - pattern: 'x = "([^"]+)"'
`,
			substr: "scrape.url",
		},
		{
			name: "no title items",
			config: `
scrape:
  url: "http://x/status.html"
`,
			substr: "scrape.title",
		},
		{
			name: "item without a pattern",
			config: `
scrape:
  url: "http://x/status.html"
  title:
    - format: "%.0f W"
`,
			substr: "pattern is required",
		},
		{
			name: "pattern without a capture group",
			config: `
scrape:
  url: "http://x/status.html"
  title:
    - pattern: 'webdata_now_p'
`,
			substr: "capture group",
		},
		{
			name: "pattern that does not compile",
			config: `
scrape:
  url: "http://x/status.html"
  title:
    - pattern: '([unclosed'
`,
			substr: "does not compile",
		},
		{
			name: "entity in a scrape item",
			config: `
scrape:
  url: "http://x/status.html"
  title:
    - pattern: 'x = "([^"]+)"'
      entity: sensor.wrong
`,
			substr: "entity does not apply",
		},
		{
			name: "dropdown item without a label",
			config: `
scrape:
  url: "http://x/status.html"
  title:
    - pattern: 'x = "([^"]+)"'
  menu:
    - pattern: 'y = "([^"]+)"'
`,
			substr: "label is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantError(t, tt.config, tt.substr)
		})
	}
}

func TestPatternInAHomeAssistantItemIsRejected(t *testing.T) {
	wantError(t, `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      pattern: 'x = "([^"]+)"'
`, "pattern does not apply")
}

func TestConfigDirFollowsXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg")

	dir, err := ConfigDir()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join("/tmp/xdg", "solarmac"); dir != want {
		t.Errorf("ConfigDir() = %q, want %q", dir, want)
	}
}

func TestConfigDirFallsBackToDotConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	dir, err := ConfigDir()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// os.UserConfigDir would return ~/Library/Application Support on macOS, which is
	// not a place anyone edits a YAML file by hand.
	if want := filepath.Join(home, ".config", "solarmac"); dir != want {
		t.Errorf("ConfigDir() = %q, want %q", dir, want)
	}
}

func TestLegacyConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	dir, err := LegacyConfigDir()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join(home, ".solarmac"); dir != want {
		t.Errorf("LegacyConfigDir() = %q, want %q", dir, want)
	}
}

func TestLoadPrefersXDGOverLegacy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Chdir(t.TempDir())

	writeInto(t, filepath.Join(home, ".config", "solarmac"), "http://xdg:8123")
	writeInto(t, filepath.Join(home, ".solarmac"), "http://legacy:8123")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HomeAssistant.URL != "http://xdg:8123" {
		t.Errorf("URL = %q, want the XDG location to win", cfg.HomeAssistant.URL)
	}
	if cfg.FromLegacyPath() {
		t.Error("FromLegacyPath() = true, want false for the XDG location")
	}
}

func TestLoadStillReadsLegacyLocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Chdir(t.TempDir())

	writeInto(t, filepath.Join(home, ".solarmac"), "http://legacy:8123")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HomeAssistant.URL != "http://legacy:8123" {
		t.Errorf("URL = %q, want the legacy location to still be read", cfg.HomeAssistant.URL)
	}
	if !cfg.FromLegacyPath() {
		t.Error("FromLegacyPath() = false, want true so the caller can nudge the user")
	}
}

func TestLoadPrefersWorkingDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	work := t.TempDir()
	t.Chdir(work)

	writeInto(t, work, "http://local:8123")
	writeInto(t, filepath.Join(home, ".config", "solarmac"), "http://xdg:8123")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HomeAssistant.URL != "http://local:8123" {
		t.Errorf("URL = %q, want the working directory to win for development", cfg.HomeAssistant.URL)
	}
}

func TestLoadRecordsThePathItUsed(t *testing.T) {
	path := writeConfig(t, minimalScrape)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Path != path {
		t.Errorf("Path = %q, want %q", cfg.Path, path)
	}
	if cfg.FromLegacyPath() {
		t.Error("an explicit path is not the legacy location")
	}
}

// writeInto writes a minimal Home Assistant configuration into dir.
func writeInto(t *testing.T, dir, url string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	content := `
homeassistant:
  url: "` + url + `"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
`
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadScaleFactor(t *testing.T) {
	cfg := mustLoad(t, `
emoji:
  ramps:
    pv:
      - { min: 12.5, emoji: "☀️" }
      - { min: 0, emoji: "🌚" }
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.haustechnik_pv_produktion
      format: "%.2f kW"
      scale: 0.001
      ramp: pv
`)

	item := cfg.HomeAssistant.Title[0]
	if item.Scale != 0.001 {
		t.Errorf("Scale = %v, want 0.001", item.Scale)
	}

	// The ramp thresholds are written in the scaled unit, so 13000 W must reach the top.
	if got := cfg.Renderer().Render(item.Style, "13000", "W"); got != "☀️ 13.00 kW" {
		t.Errorf("Render = %q, want ☀️ 13.00 kW", got)
	}
}

func TestScaleNeedsANumericFormat(t *testing.T) {
	for _, format := range []string{"", "%s"} {
		t.Run(format, func(t *testing.T) {
			wantError(t, `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "`+format+`"
      scale: 0.001
`, "scale needs a numeric format")
		})
	}
}

func TestTransportDefaultsToWebSocket(t *testing.T) {
	cfg := mustLoad(t, `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  title:
    - entity: sensor.x
      format: "%.0f W"
`)

	if got := cfg.HomeAssistant.Transport; got != TransportWebSocket {
		t.Errorf("Transport = %q, want %q", got, TransportWebSocket)
	}
}

func TestTransportCanBeSet(t *testing.T) {
	tests := []struct {
		value string
		want  Transport
	}{
		{"websocket", TransportWebSocket},
		{"rest", TransportREST},
		{"REST", TransportREST},
		{" websocket ", TransportWebSocket},
	}

	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			cfg := mustLoad(t, `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  transport: "`+tt.value+`"
  title:
    - entity: sensor.x
      format: "%.0f W"
`)

			if got := cfg.HomeAssistant.Transport; got != tt.want {
				t.Errorf("Transport = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUnknownTransportIsRejected(t *testing.T) {
	// Falling back silently would turn a typo into a performance question nobody
	// thinks to ask.
	wantError(t, `
homeassistant:
  url: "http://ha:8123"
  token: "t"
  transport: "graphql"
  title:
    - entity: sensor.x
      format: "%.0f W"
`, "unknown homeassistant.transport")
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "absent.yaml"))
	if err == nil {
		t.Fatal("expected an error for a missing config file")
	}
}
