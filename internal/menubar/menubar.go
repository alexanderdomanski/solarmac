// Package menubar manages the macOS menu bar: it renders the values a source delivers
// into the title and the dropdown.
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

// snapshot is one complete render state. A source emits it whenever the values change.
// Values that could not be read are present but empty, so a single failing entity does
// not blank the whole menu bar.
type snapshot struct {
	Title []value
	Menu  []value
	Err   error
}

// source delivers snapshots until ctx is done. Run blocks.
//
// The interface exists because the two sources have opposite shapes: an HTML status page
// has to be polled, while Home Assistant can push. Everything downstream of emit is
// identical, so only the delivery differs.
type source interface {
	Run(ctx context.Context, emit func(snapshot))
}

// fetchFunc retrieves the values for the title and the dropdown. It returns whatever it
// could read even when it also returns an error.
type fetchFunc func(ctx context.Context) (title, menu []value, err error)

// pollSource asks a fetchFunc for values at a fixed interval.
type pollSource struct {
	interval time.Duration
	fetch    fetchFunc
}

// Run emits once immediately and then at every tick.
func (s pollSource) Run(ctx context.Context, emit func(snapshot)) {
	s.once(ctx, emit)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.once(ctx, emit)
		case <-ctx.Done():
			return
		}
	}
}

// once performs a single fetch under a deadline derived from the interval.
func (s pollSource) once(parent context.Context, emit func(snapshot)) {
	ctx, cancel := context.WithTimeout(parent, s.timeout())
	defer cancel()

	title, menu, err := s.fetch(ctx)
	emit(snapshot{Title: title, Menu: menu, Err: err})
}

// timeout bounds a single fetch.
func (s pollSource) timeout() time.Duration {
	if s.interval < minPollTimeout {
		return minPollTimeout
	}

	return s.interval
}

// monitor renders the snapshots a source delivers.
type monitor struct {
	renderer display.Renderer
	source   source

	// setTitle applies the rendered title. It is a field so tests can observe the
	// output without starting AppKit.
	setTitle func(string)

	// errors and updated are only touched from the goroutine that calls apply, which
	// is the source's own goroutine.
	errors  errorLog
	updated time.Time

	// mu guards items, which apply writes and menuet's dropdown callback reads on
	// another thread.
	mu    sync.RWMutex
	items []menuet.MenuItem
}

// MacMenuBar renders the configured source in the menu bar until ctx is done.
func MacMenuBar(ctx context.Context, cfg *config.Config) {
	newMonitor(cfg).run(ctx)
}

// newMonitor assembles a monitor for the configured source.
func newMonitor(cfg *config.Config) *monitor {
	return &monitor{
		renderer: cfg.Renderer(),
		source:   sourceFor(cfg),
		setTitle: setMenuetTitle,
	}
}

// sourceFor selects the source. Home Assistant wins when both are configured, so a
// scrape section can stay in the file as a fallback. Home Assistant streams unless the
// configuration asks for polling; a status page has to be polled because it cannot push.
func sourceFor(cfg *config.Config) source {
	if cfg.UsesHomeAssistant() {
		if cfg.HomeAssistant.Transport == config.TransportREST {
			return pollSource{interval: cfg.UpdateTimeSec, fetch: homeAssistantFetcher(cfg)}
		}

		return newStreamSource(cfg)
	}

	return pollSource{interval: cfg.UpdateTimeSec, fetch: scrapeFetcher(cfg)}
}

// run registers with menuet and hands control to the source.
func (m *monitor) run(ctx context.Context) {
	menuet.App().Label = appLabel
	menuet.App().Children = m.children

	m.source.Run(ctx, m.apply)
}

// apply renders a snapshot into title and dropdown.
func (m *monitor) apply(s snapshot) {
	if line := m.errors.Report(s.Err); line != "" {
		log.Println(line)
	}
	if s.Err == nil {
		m.updated = time.Now()
	}

	m.setTitle(buildTitle(s.Title, m.renderer))
	m.setItems(buildMenu(s.Menu, m.renderer, m.updated, m.errors.Last()))
}

// setItems replaces the dropdown snapshot.
func (m *monitor) setItems(items []menuet.MenuItem) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.items = items
}

// children returns the dropdown snapshot. menuet calls it when the menu is opened,
// which happens on a different thread than the source.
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
