package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/display"
)

// haAnswers is a complete set of Home Assistant answers, mirroring a real SUN2000 setup.
func haAnswers(tokenFile string) Answers {
	pv, err := DerivePowerRamp(14000)
	if err != nil {
		panic(err)
	}

	return Answers{
		UpdateTimeSec: 10,
		EmojiEnabled:  true,
		Ramps: []NamedRamp{
			{Name: PowerRampName, Ramp: pv},
			{Name: BatteryRampName, Ramp: BatteryRamp()},
		},
		Source: SourceHomeAssistant,
		HomeAssistant: HomeAssistantAnswers{
			URL:       "http://192.168.13.10:8123",
			TokenFile: tokenFile,
			Title: []ItemAnswer{
				{Entity: "sensor.haustechnik_pv_produktion", Format: "%.0f W", Ramp: PowerRampName},
				{Entity: "sensor.haustechnik_pv_ertrag_heute", Format: "%.1f kWh"},
			},
			Menu: []ItemAnswer{
				{Entity: "sensor.haustechnik_batterie_ladezustand", Label: "Batterie", Format: "%.0f %%", Ramp: BatteryRampName},
				{Entity: "sensor.haustechnik_wechselrichter_master_status", Label: "Status"},
			},
		},
	}
}

// scrapeAnswers is a complete set of scrape answers built from the deye preset.
func scrapeAnswers() Answers {
	preset, ok := PresetByID("deye")
	if !ok {
		panic("deye preset missing")
	}

	pv, err := DerivePowerRamp(600)
	if err != nil {
		panic(err)
	}

	answers := Answers{
		UpdateTimeSec: 5,
		EmojiEnabled:  true,
		Ramps:         []NamedRamp{{Name: PowerRampName, Ramp: pv}},
		Source:        SourceScrape,
		Scrape: ScrapeAnswers{
			URL:      "http://192.168.1.100/status.html",
			Username: "admin",
			Password: "admin",
		},
	}

	for _, item := range preset.Title {
		answers.Scrape.Title = append(answers.Scrape.Title, ItemAnswer{
			Pattern: item.Pattern, Format: item.Format, Ramp: item.Ramp,
		})
	}
	for _, item := range preset.Menu {
		answers.Scrape.Menu = append(answers.Scrape.Menu, ItemAnswer{
			Label: item.Label, Pattern: item.Pattern, Format: item.Format, Ramp: item.Ramp,
		})
	}

	return answers
}

// writeTokenFile creates a token file so config.Load can resolve it.
func writeTokenFile(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("token-value"), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestRenderHomeAssistantIsLoadable(t *testing.T) {
	tokenFile := writeTokenFile(t)

	rendered, err := Render(haAnswers(tokenFile))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(rendered), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("generated config does not load: %v\n\n%s", err, rendered)
	}

	if !cfg.UsesHomeAssistant() {
		t.Error("generated config should select the Home Assistant source")
	}
	if cfg.UpdateTimeSec.Seconds() != 10 {
		t.Errorf("UpdateTimeSec = %v, want 10s", cfg.UpdateTimeSec)
	}
	if cfg.HomeAssistant.Token != "token-value" {
		t.Errorf("Token = %q, want the contents of the token file", cfg.HomeAssistant.Token)
	}
	if len(cfg.HomeAssistant.Title) != 2 {
		t.Fatalf("len(Title) = %d, want 2", len(cfg.HomeAssistant.Title))
	}
	if len(cfg.HomeAssistant.Menu) != 2 {
		t.Fatalf("len(Menu) = %d, want 2", len(cfg.HomeAssistant.Menu))
	}

	// The rendered ramps must resolve, and the emoji must match the derived thresholds.
	renderer := cfg.Renderer()
	if got := renderer.Render(cfg.HomeAssistant.Title[0].Style, "14038", "W"); got != "☀️ 14038 W" {
		t.Errorf("rendered title item = %q, want ☀️ 14038 W", got)
	}
	if got := renderer.Render(cfg.HomeAssistant.Menu[0].Style, "100", "%"); got != "🟩 100 %" {
		t.Errorf("rendered menu item = %q, want 🟩 100 %%", got)
	}
}

func TestRenderKeepsTokenOutOfTheConfig(t *testing.T) {
	answers := haAnswers("~/.homeassistant")

	rendered, err := Render(answers)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.Contains(rendered, "token:") {
		t.Errorf("rendered config should reference a token file, not inline the token:\n%s", rendered)
	}
	if !strings.Contains(rendered, "token_file: '~/.homeassistant'") {
		t.Errorf("rendered config is missing the token file reference:\n%s", rendered)
	}
}

func TestRenderScrapeSection(t *testing.T) {
	rendered, err := Render(scrapeAnswers())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, want := range []string{
		"scrape:",
		"url: 'http://192.168.1.100/status.html'",
		"username: 'admin'",
		`pattern: 'var webdata_now_p = "([^"]+)";'`,
		"format: '%.0f W'",
		"label: 'Total yield'",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered config is missing %q:\n%s", want, rendered)
		}
	}

	if strings.Contains(rendered, "homeassistant:") {
		t.Error("only the chosen source should be written")
	}
}

func TestRenderOnlyWritesTheChosenSource(t *testing.T) {
	rendered, err := Render(haAnswers("~/.homeassistant"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.Contains(rendered, "scrape:") {
		t.Error("the scrape section must be absent when Home Assistant was chosen")
	}
}

func TestRenderQuotesAwkwardValues(t *testing.T) {
	answers := scrapeAnswers()
	answers.Scrape.Password = "pa'ss\"word"
	answers.Scrape.Title[0].Pattern = `it's "([^"]+)"`

	rendered, err := Render(answers)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Single-quoted YAML escapes an apostrophe by doubling it and needs no other escapes.
	if !strings.Contains(rendered, `password: 'pa''ss"word'`) {
		t.Errorf("password is not quoted safely:\n%s", rendered)
	}
	if !strings.Contains(rendered, `pattern: 'it''s "([^"]+)"'`) {
		t.Errorf("pattern is not quoted safely:\n%s", rendered)
	}
}

func TestRenderDisabledEmoji(t *testing.T) {
	answers := haAnswers("~/.homeassistant")
	answers.EmojiEnabled = false

	rendered, err := Render(answers)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(rendered, "enabled: false") {
		t.Errorf("rendered config should disable emoji:\n%s", rendered)
	}
	// The ramps stay in the file so the choice can be reverted by editing one line.
	if !strings.Contains(rendered, "ramps:") {
		t.Errorf("ramps should survive disabling emoji:\n%s", rendered)
	}
}

func TestRenderWithoutRamps(t *testing.T) {
	answers := haAnswers("~/.homeassistant")
	answers.Ramps = nil
	answers.EmojiEnabled = false
	for i := range answers.HomeAssistant.Title {
		answers.HomeAssistant.Title[i].Ramp = ""
	}
	for i := range answers.HomeAssistant.Menu {
		answers.HomeAssistant.Menu[i].Ramp = ""
	}

	rendered, err := Render(answers)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(rendered, "ramps:") {
		t.Errorf("no ramps means no ramps key:\n%s", rendered)
	}
}

func TestRenderThresholdsWithoutTrailingZeros(t *testing.T) {
	answers := haAnswers("~/.homeassistant")
	answers.Ramps = []NamedRamp{{
		Name: PowerRampName,
		Ramp: display.Ramp{{Min: 12000, Emoji: "☀️"}, {Min: 0.05, Emoji: "📥"}},
	}}

	rendered, err := Render(answers)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(rendered, "min: 12000,") {
		t.Errorf("whole numbers should stay whole:\n%s", rendered)
	}
	if !strings.Contains(rendered, "min: 0.05,") {
		t.Errorf("fractional thresholds must survive:\n%s", rendered)
	}
}

func TestRenderRejectsIncompleteAnswers(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Answers)
		wantErr string
	}{
		{
			name:    "no source",
			mutate:  func(a *Answers) { a.Source = "" },
			wantErr: "source",
		},
		{
			name:    "no title items",
			mutate:  func(a *Answers) { a.HomeAssistant.Title = nil },
			wantErr: "title",
		},
		{
			name:    "no home assistant url",
			mutate:  func(a *Answers) { a.HomeAssistant.URL = "" },
			wantErr: "url",
		},
		{
			name:    "no interval",
			mutate:  func(a *Answers) { a.UpdateTimeSec = 0 },
			wantErr: "update_time_s",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answers := haAnswers("~/.homeassistant")
			tt.mutate(&answers)

			_, err := Render(answers)
			if err == nil {
				t.Fatalf("expected an error mentioning %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}
