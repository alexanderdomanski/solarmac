package setup

import (
	"bytes"
	"strings"
	"testing"
)

// newTestPrompter wires a prompter to scripted input and a captured output buffer.
func newTestPrompter(input string) (*Prompter, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return NewPrompter(strings.NewReader(input), out), out
}

func TestPrompterText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		def   string
		want  string
	}{
		{"answer given", "192.168.13.10\n", "", "192.168.13.10"},
		{"empty falls back to default", "\n", "fallback", "fallback"},
		{"answer wins over default", "given\n", "fallback", "given"},
		{"surrounding space is trimmed", "  spaced  \n", "", "spaced"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, out := newTestPrompter(tt.input)

			got, err := p.Text("Host", tt.def)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Text() = %q, want %q", got, tt.want)
			}
			if !strings.Contains(out.String(), "Host") {
				t.Errorf("prompt %q does not contain the question", out.String())
			}
		})
	}
}

func TestPrompterTextShowsDefault(t *testing.T) {
	p, out := newTestPrompter("\n")

	if _, err := p.Text("Host", "192.168.13.10"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out.String(), "192.168.13.10") {
		t.Errorf("prompt %q does not show the default", out.String())
	}
}

func TestPrompterRequiredReasksOnEmptyInput(t *testing.T) {
	p, out := newTestPrompter("\n\nfinally\n")

	got, err := p.Required("Token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "finally" {
		t.Errorf("Required() = %q, want finally", got)
	}
	if strings.Count(out.String(), "Token") != 3 {
		t.Errorf("expected the question three times, got %q", out.String())
	}
}

func TestPrompterInt(t *testing.T) {
	tests := []struct {
		name  string
		input string
		def   int
		want  int
	}{
		{"answer given", "30\n", 10, 30},
		{"empty falls back to default", "\n", 10, 10},
		{"reasks after garbage", "abc\n42\n", 10, 42},
		{"reasks after negative", "-1\n7\n", 10, 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newTestPrompter(tt.input)

			got, err := p.Int("Interval", tt.def)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Int() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestPrompterFloat(t *testing.T) {
	tests := []struct {
		name  string
		input string
		def   float64
		want  float64
	}{
		{"answer given", "14000\n", 0, 14000},
		{"decimal point", "14.5\n", 0, 14.5},
		{"decimal comma is accepted", "14,5\n", 0, 14.5},
		{"empty falls back to default", "\n", 600, 600},
		{"reasks after garbage", "lots\n8000\n", 0, 8000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newTestPrompter(tt.input)

			got, err := p.Float("Peak power", tt.def)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Float() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPrompterConfirm(t *testing.T) {
	tests := []struct {
		name  string
		input string
		def   bool
		want  bool
	}{
		{"y", "y\n", false, true},
		{"uppercase Y", "Y\n", false, true},
		{"yes", "yes\n", false, true},
		{"n", "n\n", true, false},
		{"no", "no\n", true, false},
		{"empty keeps default true", "\n", true, true},
		{"empty keeps default false", "\n", false, false},
		{"reasks after garbage", "maybe\ny\n", false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newTestPrompter(tt.input)

			got, err := p.Confirm("Enable emoji", tt.def)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Confirm() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPrompterConfirmShowsDefaultHint(t *testing.T) {
	p, out := newTestPrompter("\n")
	if _, err := p.Confirm("Enable emoji", true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out.String(), "[Y/n]") {
		t.Errorf("prompt %q should mark the default answer", out.String())
	}

	p, out = newTestPrompter("\n")
	if _, err := p.Confirm("Enable emoji", false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out.String(), "[y/N]") {
		t.Errorf("prompt %q should mark the default answer", out.String())
	}
}

func TestPrompterChoose(t *testing.T) {
	options := []string{"Home Assistant", "HTML scraping"}

	tests := []struct {
		name  string
		input string
		def   int
		want  int
	}{
		{"first option", "1\n", 0, 0},
		{"second option", "2\n", 0, 1},
		{"empty falls back to default", "\n", 1, 1},
		{"reasks when out of range", "3\n2\n", 0, 1},
		{"reasks after garbage", "x\n1\n", 0, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, out := newTestPrompter(tt.input)

			got, err := p.Choose("Source", options, tt.def)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Choose() = %d, want %d", got, tt.want)
			}
			for _, option := range options {
				if !strings.Contains(out.String(), option) {
					t.Errorf("output %q is missing option %q", out.String(), option)
				}
			}
		})
	}
}

func TestPrompterMultiChoose(t *testing.T) {
	options := []string{"a", "b", "c", "d"}

	tests := []struct {
		name  string
		input string
		want  []int
	}{
		{"comma separated", "1,3\n", []int{0, 2}},
		{"space separated", "1 3\n", []int{0, 2}},
		{"mixed separators and spaces", " 1 , 4 \n", []int{0, 3}},
		{"duplicates collapse", "2,2,2\n", []int{1}},
		{"empty selects nothing", "\n", nil},
		{"reasks when out of range", "9\n2\n", []int{1}},
		{"reasks after garbage", "x\n1\n", []int{0}},
		{"input order is preserved", "3,1\n", []int{2, 0}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newTestPrompter(tt.input)

			got, err := p.MultiChoose("Pick", options)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("MultiChoose() = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("MultiChoose() = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestPrompterFailsOnClosedInput(t *testing.T) {
	// A non-interactive invocation must abort instead of looping forever.
	p, _ := newTestPrompter("")

	if _, err := p.Required("Token"); err == nil {
		t.Error("Required() should fail when input ends")
	}

	p, _ = newTestPrompter("")
	if _, err := p.Text("Host", "default"); err == nil {
		t.Error("Text() should fail when input ends")
	}
}

func TestPrompterSection(t *testing.T) {
	p, out := newTestPrompter("")
	p.Section("Home Assistant")

	if !strings.Contains(out.String(), "Home Assistant") {
		t.Errorf("output %q is missing the section heading", out.String())
	}
}
