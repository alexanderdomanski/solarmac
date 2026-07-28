package menubar

import (
	"context"
	"log"
	"sync"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/hass"
)

// streamSource renders Home Assistant updates as they arrive instead of polling for them.
type streamSource struct {
	client *hass.Client
	title  []config.Item
	menu   []config.Item
}

// newStreamSource builds a streaming source for the configured entities.
func newStreamSource(cfg *config.Config) streamSource {
	ha := cfg.HomeAssistant
	client := hass.New(ha.URL, ha.Token)

	// Subscribing to an entity Home Assistant does not know succeeds silently, so
	// without this a typo would render an empty value forever with nothing in the log.
	client.OnMissing = func(entities []string) {
		for _, entity := range entities {
			log.Printf("home assistant does not know %s, it will stay empty", entity)
		}
	}

	return streamSource{client: client, title: ha.Title, menu: ha.Menu}
}

// Run subscribes and emits a snapshot for every state change. It returns when ctx is done
// or when the failure turns out to be permanent, such as a rejected token.
func (s streamSource) Run(ctx context.Context, emit func(snapshot)) {
	// The last states survive a reconnect so a brief outage does not blank the menu bar;
	// the ageing timestamp and the error row carry the truth instead.
	var (
		mu     sync.Mutex
		states = map[string]hass.State{}
	)

	render := func(err error) {
		mu.Lock()
		title := valuesFor(s.title, states)
		menu := valuesFor(s.menu, states)
		mu.Unlock()

		emit(snapshot{Title: title, Menu: menu, Err: err})
	}

	onUpdate := func(current map[string]hass.State) {
		mu.Lock()
		states = make(map[string]hass.State, len(current))
		for id, state := range current {
			states[id] = state
		}
		mu.Unlock()

		render(nil)
	}

	err := s.client.Stream(ctx, s.entities(), onUpdate, func(err error) { render(err) })
	if err != nil && ctx.Err() == nil {
		render(err)
	}
}

// entities returns every distinct entity the configuration references.
// One subscription covers all of them, so duplicates only cost noise.
func (s streamSource) entities() []string {
	seen := make(map[string]bool, len(s.title)+len(s.menu))
	var ids []string

	for _, items := range [][]config.Item{s.title, s.menu} {
		for _, item := range items {
			if seen[item.Entity] {
				continue
			}

			seen[item.Entity] = true
			ids = append(ids, item.Entity)
		}
	}

	return ids
}
