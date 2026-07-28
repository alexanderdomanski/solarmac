package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.domanski.cloud/solarmac/internal/config"
)

// scrapeAnswers scripts a wizard run that needs no network: the scrape source with the
// deye preset asks only for the URL and credentials.
func scrapeAnswers() string {
	return strings.Join([]string{
		"2",                                // source: HTML status page
		"",                                 // emoji: yes
		"600",                              // peak power
		"1",                                // device: deye preset
		"http://192.168.1.100/status.html", // status page URL
		"",                                 // username: default
		"",                                 // password: default
		"5",                                // interval
		"",                                 // confirm write
	}, "\n") + "\n"
}

func TestDispatchWithoutArgumentsStartsTheMenuBar(t *testing.T) {
	code, runMenuBar := dispatch(nil, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})

	if code != exitOK {
		t.Errorf("code = %d, want %d", code, exitOK)
	}
	if !runMenuBar {
		t.Error("runMenuBar = false, want true when no subcommand is given")
	}
}

func TestDispatchHelp(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		t.Run(arg, func(t *testing.T) {
			stdout := &bytes.Buffer{}

			code, runMenuBar := dispatch([]string{arg}, strings.NewReader(""), stdout, &bytes.Buffer{})

			if code != exitOK {
				t.Errorf("code = %d, want %d", code, exitOK)
			}
			if runMenuBar {
				t.Error("help must not start the menu bar")
			}
			for _, want := range []string{"solarmac setup", "-print", "config.yaml"} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("usage text is missing %q:\n%s", want, stdout.String())
				}
			}
		})
	}
}

func TestDispatchUnknownCommand(t *testing.T) {
	stderr := &bytes.Buffer{}

	code, runMenuBar := dispatch([]string{"frobnicate"}, strings.NewReader(""), &bytes.Buffer{}, stderr)

	if code != exitUsage {
		t.Errorf("code = %d, want %d", code, exitUsage)
	}
	if runMenuBar {
		t.Error("an unknown command must not start the menu bar")
	}
	if !strings.Contains(stderr.String(), "frobnicate") {
		t.Errorf("the error should name the command:\n%s", stderr.String())
	}
}

func TestDispatchSetupWritesToGivenPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	stdout := &bytes.Buffer{}

	code, runMenuBar := dispatch([]string{"setup", "-o", path},
		strings.NewReader(scrapeAnswers()), stdout, &bytes.Buffer{})

	if code != exitOK {
		t.Fatalf("code = %d, want %d:\n%s", code, exitOK, stdout.String())
	}
	if runMenuBar {
		t.Error("setup must not start the menu bar")
	}

	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no configuration was written: %v", err)
	}
	if !strings.Contains(string(written), "scrape:") {
		t.Errorf("unexpected configuration:\n%s", written)
	}
}

func TestDispatchSetupPrintWritesNoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	stdout := &bytes.Buffer{}

	// Print mode skips the final confirmation, so the last scripted answer is unused.
	code, _ := dispatch([]string{"setup", "-print", "-o", path},
		strings.NewReader(scrapeAnswers()), stdout, &bytes.Buffer{})

	if code != exitOK {
		t.Fatalf("code = %d, want %d:\n%s", code, exitOK, stdout.String())
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("print mode must not write a file")
	}
	if !strings.Contains(stdout.String(), "scrape:") {
		t.Errorf("print mode should show the configuration:\n%s", stdout.String())
	}
}

func TestDispatchSetupRefusesToOverwriteWithoutForce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	stderr := &bytes.Buffer{}
	code, _ := dispatch([]string{"setup", "-o", path},
		strings.NewReader(scrapeAnswers()), &bytes.Buffer{}, stderr)

	if code != exitError {
		t.Errorf("code = %d, want %d", code, exitError)
	}
	if !strings.Contains(stderr.String(), "--force") {
		t.Errorf("the error should mention how to override:\n%s", stderr.String())
	}

	content, _ := os.ReadFile(path)
	if string(content) != "original" {
		t.Errorf("the existing configuration was modified: %q", content)
	}
}

func TestDispatchSetupOverwritesWithForce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, _ := dispatch([]string{"setup", "-force", "-o", path},
		strings.NewReader(scrapeAnswers()), &bytes.Buffer{}, &bytes.Buffer{})

	if code != exitOK {
		t.Errorf("code = %d, want %d", code, exitOK)
	}

	content, _ := os.ReadFile(path)
	if strings.Contains(string(content), "original") {
		t.Errorf("the configuration was not replaced: %q", content)
	}
}

func TestDispatchSetupRejectsUnknownFlag(t *testing.T) {
	stderr := &bytes.Buffer{}

	code, _ := dispatch([]string{"setup", "-nonsense"},
		strings.NewReader(""), &bytes.Buffer{}, stderr)

	if code != exitUsage {
		t.Errorf("code = %d, want %d", code, exitUsage)
	}
}

func TestDispatchSetupFailsOnEmptyInput(t *testing.T) {
	stderr := &bytes.Buffer{}

	code, _ := dispatch([]string{"setup", "-print"},
		strings.NewReader(""), &bytes.Buffer{}, stderr)

	if code != exitError {
		t.Errorf("code = %d, want %d", code, exitError)
	}
	if !strings.Contains(stderr.String(), "setup:") {
		t.Errorf("the failure should be reported:\n%s", stderr.String())
	}
}

func TestDescribeSource(t *testing.T) {
	tests := []struct {
		name        string
		cfg         *config.Config
		want        string
		wantNoMatch string
	}{
		{
			name: "websocket does not mention an interval",
			cfg: &config.Config{
				UpdateTimeSec: 10 * time.Second,
				HomeAssistant: &config.HomeAssistant{URL: "http://ha:8123", Transport: config.TransportWebSocket},
			},
			want:        "live over websocket",
			wantNoMatch: "10s",
		},
		{
			name: "rest mentions the interval",
			cfg: &config.Config{
				UpdateTimeSec: 10 * time.Second,
				HomeAssistant: &config.HomeAssistant{URL: "http://ha:8123", Transport: config.TransportREST},
			},
			want: "polled every 10s",
		},
		{
			name: "scrape mentions the interval",
			cfg: &config.Config{
				UpdateTimeSec: 5 * time.Second,
				Scrape:        &config.Scrape{URL: "http://inverter/status.html"},
			},
			want: "polled every 5s",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := describeSource(tt.cfg)
			if !strings.Contains(got, tt.want) {
				t.Errorf("describeSource() = %q, want it to contain %q", got, tt.want)
			}
			if tt.wantNoMatch != "" && strings.Contains(got, tt.wantNoMatch) {
				t.Errorf("describeSource() = %q, should not mention %q", got, tt.wantNoMatch)
			}
		})
	}
}
