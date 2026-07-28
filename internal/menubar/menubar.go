// Package menubar manages the macOS menu bar: it polls the configured source and shows
// the values in the title and in the dropdown.
package menubar

import (
	"context"
	"log"
	"sync"
	"time"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/display"
	"go.domanski.cloud/solarmac/internal/hass"
	"go.domanski.cloud/solarmac/internal/scrape"

	"github.com/caseymrm/menuet/v2"
)

// appLabel identifies the application to menuet.
const appLabel = "Solarmac"

// minPollTimeout is the floor for a single poll's deadline. The deadline follows the
// refresh interval so a hanging source cannot stall the ticker, but a very short
// interval must not cut off a healthy request.
const minPollTimeout = 5 * time.Second

// fetchFunc retrieves the values for the title and the dropdown. It returns whatever it
// could read even when it also returns an error, so a single failing entity does not
// blank the whole menu bar.
type fetchFunc func(ctx context.Context) (title, menu []value, err error)

// monitor polls a source and keeps the rendered menu up to date.
type monitor struct {
	interval time.Duration
	renderer display.Renderer
	fetch    fetchFunc

	// setTitle applies the rendered title. It is a field so tests can observe the
	// output without starting AppKit.
	setTitle func(string)

	// errors is only touched by the polling goroutine.
	errors  errorLog
	updated time.Time

	// mu guards items, which the polling goroutine writes and menuet's dropdown
	// callback reads on another thread.
	mu    sync.RWMutex
	items []menuet.MenuItem
}

// MacMenuBar polls the configured source and updates the menu bar until ctx is done.
func MacMenuBar(ctx context.Context, cfg *config.Config) {
	newMonitor(cfg).run(ctx)
}

// newMonitor assembles a monitor for the configured source.
func newMonitor(cfg *config.Config) *monitor {
	return &monitor{
		interval: cfg.UpdateTimeSec,
		renderer: cfg.Renderer(),
		fetch:    fetcherFor(cfg),
		setTitle: setMenuetTitle,
	}
}

// fetcherFor selects the source. Home Assistant wins when both are configured, so a
// scrape section can stay in the file as a fallback.
func fetcherFor(cfg *config.Config) fetchFunc {
	if cfg.UsesHomeAssistant() {
		return homeAssistantFetcher(cfg)
	}

	return scrapeFetcher(cfg)
}

// run performs an initial poll and then repeats at the configured interval.
func (m *monitor) run(ctx context.Context) {
	menuet.App().Label = appLabel
	menuet.App().Children = m.children

	m.poll(ctx)

	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			m.poll(ctx)
		case <-ctx.Done():
			return
		}
	}
}

// poll fetches the current values and refreshes title and dropdown.
func (m *monitor) poll(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, m.pollTimeout())
	defer cancel()

	title, menu, err := m.fetch(ctx)

	if line := m.errors.Report(err); line != "" {
		log.Println(line)
	}
	if err == nil {
		m.updated = time.Now()
	}

	m.setTitle(buildTitle(title, m.renderer))
	m.setItems(buildMenu(menu, m.renderer, m.updated, m.errors.Last()))
}

// pollTimeout bounds a single poll.
func (m *monitor) pollTimeout() time.Duration {
	if m.interval < minPollTimeout {
		return minPollTimeout
	}

	return m.interval
}

// setItems replaces the dropdown snapshot.
func (m *monitor) setItems(items []menuet.MenuItem) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.items = items
}

// children returns the dropdown snapshot. menuet calls it when the menu is opened,
// which happens on a different thread than the poller.
func (m *monitor) children() []menuet.MenuItem {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.items
}

// setMenuetTitle is the production title sink.
func setMenuetTitle(title string) {
	menuet.App().SetMenuState(&menuet.MenuState{Title: title})
}

// homeAssistantFetcher reads the configured entities from Home Assistant.
func homeAssistantFetcher(cfg *config.Config) fetchFunc {
	ha := cfg.HomeAssistant
	client := hass.New(ha.URL, ha.Token)

	return func(ctx context.Context) ([]value, []value, error) {
		states, err := fetchStates(ctx, client, ha.Title, ha.Menu)

		return valuesFor(ha.Title, states), valuesFor(ha.Menu, states), err
	}
}

// fetchStates reads every distinct entity referenced by the items. Entities used twice
// are fetched once. The first failure is returned, but the remaining states are kept so
// the menu bar can still show what is available.
func fetchStates(ctx context.Context, client *hass.Client, groups ...[]config.Item) (map[string]hass.State, error) {
	states := map[string]hass.State{}

	var firstErr error

	for _, items := range groups {
		for _, item := range items {
			if _, done := states[item.Entity]; done {
				continue
			}

			state, err := client.State(ctx, item.Entity)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}

			states[item.Entity] = state
		}
	}

	return states, firstErr
}

// valuesFor pairs each configured item with the state that was fetched for it.
// A missing state yields an empty value, which renders as a placeholder.
func valuesFor(items []config.Item, states map[string]hass.State) []value {
	values := make([]value, 0, len(items))

	for _, item := range items {
		state, ok := states[item.Entity]

		v := value{Style: item.Style, Label: item.Entity}
		if ok {
			v.Raw = state.State
			v.Unit = state.Unit()
			if name := state.FriendlyName(); name != "" {
				v.Label = name
			}
		}

		values = append(values, v)
	}

	return values
}

// scrapeFetcher extracts the configured patterns from a status page. The page is
// fetched once per poll, no matter how many values are configured.
func scrapeFetcher(cfg *config.Config) fetchFunc {
	s := cfg.Scrape
	client := scrape.New(s.URL, s.Username, s.Password)

	return func(ctx context.Context) ([]value, []value, error) {
		body, err := client.Fetch(ctx)
		if err != nil {
			// Without a page nothing can be extracted; empty values render as placeholders.
			return valuesForPatterns(s.Title, ""), valuesForPatterns(s.Menu, ""), err
		}

		title, titleErr := extractValues(s.Title, body)
		menu, menuErr := extractValues(s.Menu, body)

		if titleErr != nil {
			return title, menu, titleErr
		}

		return title, menu, menuErr
	}
}

// extractValues applies each item's pattern to the page, keeping whatever matched.
// The first failure is reported so it reaches the log and the dropdown.
func extractValues(items []config.Item, body string) ([]value, error) {
	values := make([]value, 0, len(items))

	var firstErr error

	for _, item := range items {
		v := value{Style: item.Style}

		raw, err := scrape.Extract(body, item.Regexp)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
		} else {
			v.Raw = raw
		}

		values = append(values, v)
	}

	return values, firstErr
}

// valuesForPatterns returns empty values for every item, used when the page is unreachable.
func valuesForPatterns(items []config.Item, body string) []value {
	values, _ := extractValues(items, body)
	return values
}
