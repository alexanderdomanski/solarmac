package setup

import (
	"regexp"
	"testing"

	"go.domanski.cloud/solarmac/internal/display"
)

func TestPresetsAreNotEmpty(t *testing.T) {
	if len(Presets()) == 0 {
		t.Fatal("Presets() returned nothing")
	}
}

func TestPresetByID(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{"deye", true},
		{"DEYE", true},
		{"nope", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			_, ok := PresetByID(tt.id)
			if ok != tt.want {
				t.Errorf("PresetByID(%q) found = %v, want %v", tt.id, ok, tt.want)
			}
		})
	}
}

func TestDeyePresetCoversStickFields(t *testing.T) {
	preset, ok := PresetByID("deye")
	if !ok {
		t.Fatal("deye preset missing")
	}

	if len(preset.Title) != 2 {
		t.Fatalf("len(Title) = %d, want 2 (power and daily yield)", len(preset.Title))
	}
	if len(preset.Menu) == 0 {
		t.Error("deye preset should offer at least one dropdown item")
	}

	// The stick exposes these three JavaScript variables on its status page.
	wantPatterns := []string{"webdata_now_p", "webdata_today_e", "webdata_total_e"}
	found := map[string]bool{}
	for _, item := range append(append([]PresetItem{}, preset.Title...), preset.Menu...) {
		for _, want := range wantPatterns {
			if regexp.MustCompile(want).MatchString(item.Pattern) {
				found[want] = true
			}
		}
	}

	for _, want := range wantPatterns {
		if !found[want] {
			t.Errorf("no preset item extracts %s", want)
		}
	}
}

func TestDeyePowerItemUsesThePowerRamp(t *testing.T) {
	preset, ok := PresetByID("deye")
	if !ok {
		t.Fatal("deye preset missing")
	}

	if preset.Title[0].Ramp != PowerRampName {
		t.Errorf("Title[0].Ramp = %q, want %q so the derived ramp resolves",
			preset.Title[0].Ramp, PowerRampName)
	}
}

func TestAllPresetsAreWellFormed(t *testing.T) {
	for _, preset := range Presets() {
		t.Run(preset.ID, func(t *testing.T) {
			if preset.ID == "" || preset.Name == "" {
				t.Errorf("preset needs an ID and a Name, got %q/%q", preset.ID, preset.Name)
			}
			if preset.URLHint == "" {
				t.Error("preset needs a URL hint so the wizard can show an example")
			}
			if len(preset.Title) == 0 {
				t.Error("preset needs at least one title item")
			}

			for _, item := range append(append([]PresetItem{}, preset.Title...), preset.Menu...) {
				re, err := regexp.Compile(item.Pattern)
				if err != nil {
					t.Errorf("pattern %q does not compile: %v", item.Pattern, err)
					continue
				}
				if re.NumSubexp() < 1 {
					t.Errorf("pattern %q has no capture group", item.Pattern)
				}
				if item.Format != "" && !display.Renderable(item.Format) {
					t.Errorf("format %q is not renderable", item.Format)
				}
			}
		})
	}
}

func TestPresetNamesForPrompt(t *testing.T) {
	names := PresetNames()

	if len(names) != len(Presets()) {
		t.Fatalf("len(PresetNames()) = %d, want %d", len(names), len(Presets()))
	}
	for i, name := range names {
		if name == "" {
			t.Errorf("PresetNames()[%d] is empty", i)
		}
	}
}
