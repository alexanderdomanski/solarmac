package menubar

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/display"
	"go.domanski.cloud/solarmac/internal/hass"
)

// titleRecorder captures the titles a monitor produces.
type titleRecorder struct {
	mu     sync.Mutex
	titles []string
}

func (r *titleRecorder) set(title string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.titles = append(r.titles, title)
}

func (r *titleRecorder) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(r.titles) == 0 {
		return ""
	}

	return r.titles[len(r.titles)-1]
}

// newTestMonitor returns a monitor with an injected source and title sink.
func newTestMonitor(src source) (*monitor, *titleRecorder) {
	recorder := &titleRecorder{}

	return &monitor{
		renderer: testRenderer,
		source:   src,
		setTitle: recorder.set,
	}, recorder
}

// fetchSource wraps a fetchFunc in a poll source with a long interval, so tests drive it
// through a single call rather than through the ticker.
func fetchSource(fetch fetchFunc) pollSource {
	return pollSource{interval: 10 * time.Second, fetch: fetch}
}

func TestMonitorApplyRendersTitleAndDropdown(t *testing.T) {
	m, recorder := newTestMonitor(nil)

	m.apply(snapshot{
		Title: []value{
			{Style: display.Style{Format: "%.0f W", Ramp: "pv"}, Raw: "14038", Unit: "W"},
			{Style: display.Style{Format: "%.1f kWh"}, Raw: "48.23", Unit: "kWh"},
		},
		Menu: []value{
			{Style: display.Style{Label: "Verbrauch", Format: "%.2f kW"}, Raw: "1.23"},
		},
	})

	if got, want := recorder.last(), "☀️ 14038 W · 48.2 kWh"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}

	items := texts(m.children())
	if len(items) != 3 {
		t.Fatalf("dropdown = %v, want value, separator and timestamp", items)
	}
	if items[0] != "Verbrauch: 1.23 kW" {
		t.Errorf("dropdown[0] = %q", items[0])
	}
	if strings.Contains(items[2], "never") {
		t.Errorf("a successful snapshot must carry a real timestamp: %q", items[2])
	}
}

func TestMonitorApplyShowsPlaceholdersOnFailure(t *testing.T) {
	m, recorder := newTestMonitor(nil)

	m.apply(snapshot{
		Title: []value{{Style: display.Style{Format: "%.0f W"}}},
		Menu:  []value{{Style: display.Style{Label: "Verbrauch", Format: "%.2f kW"}}},
		Err:   errors.New("connection refused"),
	})

	if got := recorder.last(); got != display.Unavailable {
		t.Errorf("title = %q, want %q", got, display.Unavailable)
	}

	items := texts(m.children())
	last := items[len(items)-1]
	if !strings.Contains(last, "connection refused") {
		t.Errorf("dropdown should name the failure, got %q", last)
	}
	if !strings.Contains(items[len(items)-2], "never") {
		t.Errorf("without a successful update the timestamp stays empty, got %q", items[len(items)-2])
	}
}

func TestMonitorKeepsLastTimestampWhenASnapshotFails(t *testing.T) {
	m, _ := newTestMonitor(nil)

	m.apply(snapshot{Menu: []value{{Style: display.Style{Label: "X", Format: "%.0f"}, Raw: "1"}}})
	first := m.updated

	m.apply(snapshot{Err: errors.New("connection refused")})

	if !m.updated.Equal(first) {
		t.Errorf("updated = %v, want it unchanged at %v after a failure", m.updated, first)
	}
}

func TestPollSourceTimeout(t *testing.T) {
	tests := []struct {
		interval time.Duration
		want     time.Duration
	}{
		{1 * time.Second, minPollTimeout},
		{minPollTimeout, minPollTimeout},
		{30 * time.Second, 30 * time.Second},
	}

	for _, tt := range tests {
		s := pollSource{interval: tt.interval}
		if got := s.timeout(); got != tt.want {
			t.Errorf("timeout() for interval %v = %v, want %v", tt.interval, got, tt.want)
		}
	}
}

func TestPollSourceCarriesADeadline(t *testing.T) {
	var deadlineSet bool

	src := fetchSource(func(ctx context.Context) ([]value, []value, error) {
		_, deadlineSet = ctx.Deadline()
		return nil, nil, nil
	})
	src.once(context.Background(), func(snapshot) {})

	if !deadlineSet {
		t.Error("a fetch must carry a deadline so a hanging source cannot stall the ticker")
	}
}

func TestPollSourceEmitsImmediatelyAndStopsWithTheContext(t *testing.T) {
	emitted := make(chan struct{}, 10)

	src := pollSource{
		interval: 5 * time.Millisecond,
		fetch: func(context.Context) ([]value, []value, error) {
			return nil, nil, nil
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		src.Run(ctx, func(snapshot) {
			select {
			case emitted <- struct{}{}:
			default:
			}
		})
		close(done)
	}()

	select {
	case <-emitted:
	case <-time.After(2 * time.Second):
		t.Fatal("the source should emit before the first tick")
	}

	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after the context was cancelled")
	}
}

func TestMonitorSnapshotIsRaceFree(t *testing.T) {
	// The contract is one goroutine calling apply and any number of dropdown readers:
	// menuet invokes Children on its own thread whenever the menu opens.
	m, _ := newTestMonitor(nil)

	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			m.apply(snapshot{Menu: []value{{Style: display.Style{Label: "X", Format: "%.0f"}, Raw: "1"}}})
		}
	}()

	for i := 0; i < 4; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = texts(m.children())
			}
		}()
	}

	wg.Wait()
}

func TestMonitorRunStopsWithTheContext(t *testing.T) {
	src := pollSource{
		interval: 5 * time.Millisecond,
		fetch: func(context.Context) ([]value, []value, error) {
			return nil, nil, nil
		},
	}

	m, _ := newTestMonitor(src)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		// run touches menuet.App(), which is safe without AppKit: it only assigns fields.
		m.source.Run(ctx, m.apply)
		close(done)
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the source did not return after the context was cancelled")
	}
}

func TestValuesForPairsItemsWithStates(t *testing.T) {
	items := []config.Item{
		{Style: display.Style{Format: "%.0f W"}, Entity: "sensor.present"},
		{Style: display.Style{Format: "%.0f W"}, Entity: "sensor.absent"},
	}
	states := map[string]hass.State{
		"sensor.present": {
			EntityID: "sensor.present",
			State:    "14038.0",
			Attributes: map[string]any{
				"unit_of_measurement": "W",
				"friendly_name":       "PV Produktion",
			},
		},
	}

	values := valuesFor(items, states)
	if len(values) != 2 {
		t.Fatalf("len(values) = %d, want 2", len(values))
	}

	if values[0].Raw != "14038.0" || values[0].Unit != "W" {
		t.Errorf("values[0] = %+v", values[0])
	}
	if values[0].Label != "PV Produktion" {
		t.Errorf("values[0].Label = %q, want the friendly name", values[0].Label)
	}

	if values[1].Raw != "" {
		t.Errorf("a missing state must stay empty, got %q", values[1].Raw)
	}
	if values[1].Label != "sensor.absent" {
		t.Errorf("values[1].Label = %q, want the entity ID as fallback", values[1].Label)
	}
}

func TestExtractValuesFromAStatusPage(t *testing.T) {
	const page = `
		var webdata_now_p = "1234.5";
		var webdata_today_e = "42.3";
	`

	items := []config.Item{
		{Style: display.Style{Format: "%.0f W"}, Regexp: regexp.MustCompile(`var webdata_now_p = "([^"]+)";`)},
		{Style: display.Style{Format: "%.1f kWh"}, Regexp: regexp.MustCompile(`var webdata_today_e = "([^"]+)";`)},
		{Style: display.Style{Format: "%.1f kWh"}, Regexp: regexp.MustCompile(`var webdata_absent = "([^"]+)";`)},
	}

	values, err := extractValues(items, page)
	if err == nil {
		t.Error("the missing pattern should be reported")
	}
	if len(values) != 3 {
		t.Fatalf("len(values) = %d, want 3", len(values))
	}

	if values[0].Raw != "1234.5" {
		t.Errorf("values[0].Raw = %q", values[0].Raw)
	}
	if values[1].Raw != "42.3" {
		t.Errorf("values[1].Raw = %q", values[1].Raw)
	}
	// A pattern that does not match must not hide the values that did.
	if values[2].Raw != "" {
		t.Errorf("values[2].Raw = %q, want empty", values[2].Raw)
	}
}
