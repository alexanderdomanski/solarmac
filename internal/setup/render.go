package setup

import (
	"fmt"
	"strconv"
	"strings"
	"text/template"

	"go.domanski.cloud/solarmac/internal/display"
)

// Source identifies where values come from.
type Source string

// The available sources.
const (
	SourceHomeAssistant Source = "homeassistant"
	SourceScrape        Source = "scrape"
)

// NamedRamp is an emoji ramp under the name it gets in the configuration.
// A slice rather than a map keeps the generated file's order stable.
type NamedRamp struct {
	Name string
	Ramp display.Ramp
}

// ItemAnswer is one value to display. Entity applies to Home Assistant, Pattern to
// scraping; exactly one of them is set depending on the chosen source.
type ItemAnswer struct {
	Entity  string
	Pattern string
	Label   string
	Format  string
	Ramp    string
}

// HomeAssistantAnswers holds the answers for the Home Assistant source.
type HomeAssistantAnswers struct {
	URL       string
	TokenFile string
	Title     []ItemAnswer
	Menu      []ItemAnswer
}

// ScrapeAnswers holds the answers for the HTML scraping source.
type ScrapeAnswers struct {
	URL      string
	Username string
	Password string
	Title    []ItemAnswer
	Menu     []ItemAnswer
}

// Answers is everything the wizard collected.
type Answers struct {
	UpdateTimeSec int
	EmojiEnabled  bool
	Ramps         []NamedRamp
	Source        Source
	HomeAssistant HomeAssistantAnswers
	Scrape        ScrapeAnswers
}

// Render turns the answers into a commented YAML configuration.
// The file is written with comments rather than marshalled, because it is meant to be
// edited by hand afterwards and a marshaller would drop every explanation.
func Render(a Answers) (string, error) {
	if err := a.validate(); err != nil {
		return "", err
	}

	var out strings.Builder
	if err := configTemplate.Execute(&out, a); err != nil {
		return "", fmt.Errorf("render configuration: %w", err)
	}

	return out.String(), nil
}

// validate rejects answer sets that would produce a configuration the loader refuses.
func (a Answers) validate() error {
	if a.UpdateTimeSec <= 0 {
		return fmt.Errorf("update_time_s must be positive, got %d", a.UpdateTimeSec)
	}

	switch a.Source {
	case SourceHomeAssistant:
		if a.HomeAssistant.URL == "" {
			return fmt.Errorf("homeassistant.url is required")
		}
		if len(a.HomeAssistant.Title) == 0 {
			return fmt.Errorf("homeassistant.title needs at least one item")
		}
	case SourceScrape:
		if a.Scrape.URL == "" {
			return fmt.Errorf("scrape.url is required")
		}
		if len(a.Scrape.Title) == 0 {
			return fmt.Errorf("scrape.title needs at least one item")
		}
	default:
		return fmt.Errorf("unknown source %q", a.Source)
	}

	return nil
}

// UsesHomeAssistant reports whether the Home Assistant section is written.
func (a Answers) UsesHomeAssistant() bool {
	return a.Source == SourceHomeAssistant
}

// UsesScrape reports whether the scrape section is written.
func (a Answers) UsesScrape() bool {
	return a.Source == SourceScrape
}

// yamlString quotes a value as a single-quoted YAML scalar. Single quotes need no
// escape sequences beyond doubling an apostrophe, which keeps regular expressions with
// backslashes and double quotes intact.
func yamlString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// yamlNumber renders a threshold without trailing zeros.
func yamlNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// configTemplate writes the configuration. Comments explain each knob, because the
// generated file is the documentation most users will actually read.
var configTemplate = template.Must(template.New("config").
	Funcs(template.FuncMap{"q": yamlString, "n": yamlNumber}).
	Parse(`# solarmac configuration.
# Regenerate with "solarmac setup", or edit by hand — both are supported.

# How often the values are refreshed, in seconds.
update_time_s: {{ .UpdateTimeSec }}

emoji:
  # Set this to false to hide every emoji without deleting the ramps below.
  enabled: {{ .EmojiEnabled }}
{{- if .Ramps }}

  # Named emoji ramps, referenced by an item's "ramp" field. The highest threshold at
  # or below the current value wins; a value below every threshold shows no emoji.
  # Thresholds are expressed in the unit of the sensor they are applied to.
  ramps:
{{- range .Ramps }}
    {{ .Name }}:
{{- range .Ramp }}
      - { min: {{ n .Min }}, emoji: {{ q .Emoji }} }
{{- end }}
{{- end }}
{{- end }}
{{- if .UsesHomeAssistant }}

# Values are read from Home Assistant over its REST API.
homeassistant:
  # Prefer an IP address: a .local name may not resolve while a VPN is connected.
  url: {{ q .HomeAssistant.URL }}

  # Long-lived access token, kept in its own file so this configuration can be shared.
  # Create one in Home Assistant under Profile, Security, Long-lived access tokens.
  token_file: {{ q .HomeAssistant.TokenFile }}

  # Shown in the menu bar, joined with " · ". Two or three items fit comfortably.
  title:
{{- range .HomeAssistant.Title }}
    - entity: {{ q .Entity }}
{{- if .Label }}
      label: {{ q .Label }}
{{- end }}
{{- if .Format }}
      format: {{ q .Format }}
{{- end }}
{{- if .Ramp }}
      ramp: {{ q .Ramp }}
{{- end }}
{{- end }}
{{- if .HomeAssistant.Menu }}

  # Shown in the dropdown. An item without a format falls back to the raw state and
  # its unit, which is what you want for text sensors.
  menu:
{{- range .HomeAssistant.Menu }}
    - entity: {{ q .Entity }}
{{- if .Label }}
      label: {{ q .Label }}
{{- end }}
{{- if .Format }}
      format: {{ q .Format }}
{{- end }}
{{- if .Ramp }}
      ramp: {{ q .Ramp }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}
{{- if .UsesScrape }}

# Values are extracted from an HTML status page with regular expressions.
# Every pattern needs exactly one capture group; the first group is the value.
scrape:
  url: {{ q .Scrape.URL }}
  username: {{ q .Scrape.Username }}
  password: {{ q .Scrape.Password }}

  # Shown in the menu bar, joined with " · ".
  title:
{{- range .Scrape.Title }}
    - pattern: {{ q .Pattern }}
{{- if .Label }}
      label: {{ q .Label }}
{{- end }}
{{- if .Format }}
      format: {{ q .Format }}
{{- end }}
{{- if .Ramp }}
      ramp: {{ q .Ramp }}
{{- end }}
{{- end }}
{{- if .Scrape.Menu }}

  # Shown in the dropdown.
  menu:
{{- range .Scrape.Menu }}
    - pattern: {{ q .Pattern }}
{{- if .Label }}
      label: {{ q .Label }}
{{- end }}
{{- if .Format }}
      format: {{ q .Format }}
{{- end }}
{{- if .Ramp }}
      ramp: {{ q .Ramp }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}
`))
