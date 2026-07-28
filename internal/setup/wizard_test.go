package setup

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/hass"
)

// runWizard executes the wizard with scripted answers and returns its output.
func runWizard(t *testing.T, opts Options, answers []string) (string, error) {
	t.Helper()

	out := &bytes.Buffer{}
	opts.In = strings.NewReader(strings.Join(answers, "\n") + "\n")
	opts.Out = out

	err := Run(context.Background(), opts)

	return out.String(), err
}

// fixedStates serves the sample entity list without touching a network.
func fixedStates(states []hass.State, err error) StatesFunc {
	return func(context.Context, string, string) ([]hass.State, error) {
		return states, err
	}
}

// tokenFileWith writes a token file and returns its path.
func tokenFileWith(t *testing.T, token string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestRunHomeAssistantWritesLoadableConfig(t *testing.T) {
	tokenFile := tokenFileWith(t, "live-token")
	configPath := filepath.Join(t.TempDir(), "config.yaml")

	output, err := runWizard(t, Options{
		ConfigPath: configPath,
		States:     fixedStates(sampleStates, nil),
	}, []string{
		"1",                         // source: Home Assistant
		"",                          // emoji: yes
		"14000",                     // peak power
		"http://192.168.13.10:8123", // base URL
		"1",                         // token: read from a file
		tokenFile,                   // token file
		"pv",                        // search for title entities
		"2,1",                       // production first, then daily yield
		"",                          // accept suggested format
		"",                          // accept suggested format
		"ladezustand",               // search for dropdown entities
		"1",                         // state of charge
		"",                          // accept suggested format
		"Batterie",                  // label
		"",                          // interval: default
		"",                          // confirm write
	})
	if err != nil {
		t.Fatalf("wizard failed: %v\n\n%s", err, output)
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		written, _ := os.ReadFile(configPath)
		t.Fatalf("generated config does not load: %v\n\n%s", err, written)
	}

	if !cfg.UsesHomeAssistant() {
		t.Fatal("expected the Home Assistant source")
	}
	if cfg.HomeAssistant.URL != "http://192.168.13.10:8123" {
		t.Errorf("URL = %q", cfg.HomeAssistant.URL)
	}
	if cfg.HomeAssistant.Token != "live-token" {
		t.Errorf("Token = %q, want the token file contents", cfg.HomeAssistant.Token)
	}
	if cfg.UpdateTimeSec.Seconds() != 10 {
		t.Errorf("UpdateTimeSec = %v, want the default of 10s", cfg.UpdateTimeSec)
	}

	if len(cfg.HomeAssistant.Title) != 2 {
		t.Fatalf("len(Title) = %d, want 2", len(cfg.HomeAssistant.Title))
	}
	if got := cfg.HomeAssistant.Title[0].Entity; got != "sensor.haustechnik_pv_produktion" {
		t.Errorf("Title[0].Entity = %q, want the selection order to be honoured", got)
	}
	if len(cfg.HomeAssistant.Menu) != 1 {
		t.Fatalf("len(Menu) = %d, want 1", len(cfg.HomeAssistant.Menu))
	}
	if cfg.HomeAssistant.Menu[0].Label != "Batterie" {
		t.Errorf("Menu[0].Label = %q", cfg.HomeAssistant.Menu[0].Label)
	}

	// The suggested formats and ramps have to survive into a working rendering.
	renderer := cfg.Renderer()
	if got := renderer.Render(cfg.HomeAssistant.Title[0].Style, "14038", "W"); got != "☀️ 14038 W" {
		t.Errorf("title rendering = %q, want ☀️ 14038 W", got)
	}
	if got := renderer.Render(cfg.HomeAssistant.Menu[0].Style, "100", "%"); got != "🟩 100 %" {
		t.Errorf("menu rendering = %q, want 🟩 100 %%", got)
	}

	if !strings.Contains(output, "Found 6 entities") {
		t.Errorf("output should report the discovered entity count:\n%s", output)
	}
}

func TestRunOnlyWritesReferencedRamps(t *testing.T) {
	tokenFile := tokenFileWith(t, "live-token")
	configPath := filepath.Join(t.TempDir(), "config.yaml")

	// Selecting only a kWh sensor means no ramp is referenced at all.
	if _, err := runWizard(t, Options{
		ConfigPath: configPath,
		States:     fixedStates(sampleStates, nil),
	}, []string{
		"1", "", "14000", "http://ha:8123", "1", tokenFile,
		"ertrag", "1", "", // title: daily yield only
		"", // dropdown: no search term, list all
		"", // dropdown: select nothing
		"", "",
	}); err != nil {
		t.Fatalf("wizard failed: %v", err)
	}

	written, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), "ramps:") {
		t.Errorf("no item references a ramp, so none should be written:\n%s", written)
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("generated config does not load: %v\n\n%s", err, written)
	}
	if len(cfg.Emoji.Ramps) != 0 {
		t.Errorf("Ramps = %v, want none", cfg.Emoji.Ramps)
	}
}

func TestRunFallsBackToManualEntryWhenDiscoveryFails(t *testing.T) {
	tokenFile := tokenFileWith(t, "live-token")
	configPath := filepath.Join(t.TempDir(), "config.yaml")

	output, err := runWizard(t, Options{
		ConfigPath: configPath,
		States:     fixedStates(nil, fmt.Errorf("connection refused")),
	}, []string{
		"1", "n", // source Home Assistant, no emoji
		"http://ha:8123", "1", tokenFile,
		"sensor.manual_power", "%.0f W", // title item entered by hand
		"", // no further title items
		"", // no dropdown items
		"", "",
	})
	if err != nil {
		t.Fatalf("wizard failed: %v\n\n%s", err, output)
	}

	if !strings.Contains(output, "Entity discovery failed") {
		t.Errorf("the failure should be reported:\n%s", output)
	}
	if !strings.Contains(output, "entering entity IDs by hand") {
		t.Errorf("the fallback should be announced:\n%s", output)
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("generated config does not load: %v", err)
	}
	if len(cfg.HomeAssistant.Title) != 1 || cfg.HomeAssistant.Title[0].Entity != "sensor.manual_power" {
		t.Errorf("Title = %+v, want the manually entered entity", cfg.HomeAssistant.Title)
	}
	if cfg.Renderer().Enabled {
		t.Error("emoji should be disabled")
	}
}

func TestRunPrintModeWritesNothing(t *testing.T) {
	tokenFile := tokenFileWith(t, "live-token")
	configPath := filepath.Join(t.TempDir(), "config.yaml")

	output, err := runWizard(t, Options{
		ConfigPath: configPath,
		Print:      true,
		States:     fixedStates(sampleStates, nil),
	}, []string{
		"1", "", "14000", "http://ha:8123", "1", tokenFile,
		"produktion", "1", "",
		"", "",
		"",
	})
	if err != nil {
		t.Fatalf("wizard failed: %v\n\n%s", err, output)
	}

	if _, err := os.Stat(configPath); err == nil {
		t.Error("print mode must not write a file")
	}
	if !strings.Contains(output, "homeassistant:") {
		t.Errorf("print mode should show the configuration:\n%s", output)
	}
}

func TestRunRespectsDeclinedWrite(t *testing.T) {
	tokenFile := tokenFileWith(t, "live-token")
	configPath := filepath.Join(t.TempDir(), "config.yaml")

	output, err := runWizard(t, Options{
		ConfigPath: configPath,
		States:     fixedStates(sampleStates, nil),
	}, []string{
		"1", "", "14000", "http://ha:8123", "1", tokenFile,
		"produktion", "1", "",
		"", "",
		"",  // interval
		"n", // decline the write
	})
	if err != nil {
		t.Fatalf("wizard failed: %v\n\n%s", err, output)
	}

	if _, err := os.Stat(configPath); err == nil {
		t.Error("declining the prompt must not write a file")
	}
	if !strings.Contains(output, "Nothing was written") {
		t.Errorf("the decision should be acknowledged:\n%s", output)
	}
}

func TestRunScrapeWithPreset(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")

	output, err := runWizard(t, Options{ConfigPath: configPath}, []string{
		"2",                                // source: HTML status page
		"",                                 // emoji: yes
		"600",                              // peak power of a balcony plant
		"1",                                // device: deye preset
		"http://192.168.1.100/status.html", // status page URL
		"",                                 // username: default
		"",                                 // password: default
		"5",                                // interval
		"",                                 // confirm write
	})
	if err != nil {
		t.Fatalf("wizard failed: %v\n\n%s", err, output)
	}

	written, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}

	content := string(written)
	for _, want := range []string{
		"scrape:",
		"url: 'http://192.168.1.100/status.html'",
		`pattern: 'var webdata_now_p = "([^"]+)";'`,
		"ramp: 'pv'",
		"update_time_s: 5",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("generated config is missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "homeassistant:") {
		t.Error("the Home Assistant section must not appear")
	}
}

func TestRunStoresAnEnteredTokenSeparately(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	tokenPath := filepath.Join(dir, "token")

	output, err := runWizard(t, Options{
		ConfigPath: configPath,
		TokenPath:  tokenPath,
		States:     fixedStates(sampleStates, nil),
	}, []string{
		"1", "", "14000", "http://ha:8123",
		"2",                     // token: enter it now
		"eyJhbGciOiJIUzI1NiJ9x", // the token itself
		"produktion", "1", "",
		"", "",
		"", "",
	})
	if err != nil {
		t.Fatalf("wizard failed: %v\n\n%s", err, output)
	}

	stored, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatalf("token was not stored: %v", err)
	}
	if strings.TrimSpace(string(stored)) != "eyJhbGciOiJIUzI1NiJ9x" {
		t.Errorf("stored token = %q", stored)
	}

	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("token permissions = %o, want 600", perm)
	}

	written, _ := os.ReadFile(configPath)
	if strings.Contains(string(written), "eyJhbGciOiJIUzI1NiJ9x") {
		t.Errorf("the token must not appear in the configuration:\n%s", written)
	}
	if strings.Contains(output, "eyJhbGciOiJIUzI1NiJ9x") {
		t.Errorf("the token must be masked in the output:\n%s", output)
	}
}

func TestRunFailsWhenInputEndsEarly(t *testing.T) {
	if _, err := runWizard(t, Options{States: fixedStates(sampleStates, nil)}, []string{"1"}); err == nil {
		t.Error("expected an error when the answers run out")
	}
}
