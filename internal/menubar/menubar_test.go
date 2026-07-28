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

// newTestMonitor returns a monitor with an injected fetcher and title sink.
func newTestMonitor(fetch fetchFunc) (*monitor, *titleRecorder) {
	recorder := &titleRecorder{}

	return &monitor{
		interval: 10 * time.Second,
		renderer: testRenderer,
		fetch:    fetch,
		setTitle: recorder.set,
	}, recorder
}

func TestMonitorPollRendersTitleAndDropdown(t *testing.T) {
	fetch := func(context.Context) ([]value, []value, error) {
		title := []value{
			{Style: display.Style{Format: "%.0f W", Ramp: "pv"}, Raw: "14038", Unit: "W"},
			{Style: display.Style{Format: "%.1f kWh"}, Raw: "48.23", Unit: "kWh"},
		}
		menu := []value{
			{Style: display.Style{Label: "Verbrauch", Format: "%.2f kW"}, Raw: "1.23"},
		}

		return title, menu, nil
	}

	m, recorder := newTestMonitor(fetch)
	m.poll(context.Background())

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
		t.Errorf("dropdown should carry a real timestamp after a successful poll: %q", items[2])
	}
}

func TestMonitorPollShowsPlaceholdersOnFailure(t *testing.T) {
	fetch := func(context.Context) ([]value, []value, error) {
		title := []value{{Style: display.Style{Format: "%.0f W"}}}
		menu := []value{{Style: display.Style{Label: "Verbrauch", Format: "%.2f kW"}}}

		return title, menu, errors.New("connection refused")
	}

	m, recorder := newTestMonitor(fetch)
	m.poll(context.Background())

	if got := recorder.last(); got != display.Unavailable {
		t.Errorf("title = %q, want %q", got, display.Unavailable)
	}

	items := texts(m.children())
	last := items[len(items)-1]
	if !strings.Contains(last, "connection refused") {
		t.Errorf("dropdown should name the failure, got %q", last)
	}
	if !strings.Contains(items[len(items)-2], "never") {
		t.Errorf("without a successful poll the timestamp stays empty, got %q", items[len(items)-2])
	}
}

func TestMonitorKeepsLastTimestampWhenAPollFails(t *testing.T) {
	var fail bool
	fetch := func(context.Context) ([]value, []value, error) {
		if fail {
			return nil, nil, errors.New("connection refused")
		}

		return nil, []value{{Style: display.Style{Label: "X", Format: "%.0f"}, Raw: "1"}}, nil
	}

	m, _ := newTestMonitor(fetch)
	m.poll(context.Background())
	first := m.updated

	fail = true
	m.poll(context.Background())

	if !m.updated.Equal(first) {
		t.Errorf("updated = %v, want it unchanged at %v after a failed poll", m.updated, first)
	}
}

func TestMonitorPollTimeout(t *testing.T) {
	tests := []struct {
		interval time.Duration
		want     time.Duration
	}{
		{1 * time.Second, minPollTimeout},
		{minPollTimeout, minPollTimeout},
		{30 * time.Second, 30 * time.Second},
	}

	for _, tt := range tests {
		m := &monitor{interval: tt.interval}
		if got := m.pollTimeout(); got != tt.want {
			t.Errorf("pollTimeout() for interval %v = %v, want %v", tt.interval, got, tt.want)
		}
	}
}

func TestMonitorPollHonoursTheDeadline(t *testing.T) {
	var deadlineSet bool
	fetch := func(ctx context.Context) ([]value, []value, error) {
		_, deadlineSet = ctx.Deadline()
		return nil, nil, nil
	}

	m, _ := newTestMonitor(fetch)
	m.poll(context.Background())

	if !deadlineSet {
		t.Error("a poll must carry a deadline so a hanging source cannot stall the ticker")
	}
}

func TestMonitorSnapshotIsRaceFree(t *testing.T) {
	// The contract is one polling goroutine and any number of dropdown readers: menuet
	// invokes Children on its own thread whenever the menu opens.
	fetch := func(context.Context) ([]value, []value, error) {
		return nil, []value{{Style: display.Style{Label: "X", Format: "%.0f"}, Raw: "1"}}, nil
	}

	m, _ := newTestMonitor(fetch)

	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			m.poll(context.Background())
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
	polls := make(chan struct{}, 10)
	fetch := func(context.Context) ([]value, []value, error) {
		select {
		case polls <- struct{}{}:
		default:
		}

		return nil, nil, nil
	}

	m, _ := newTestMonitor(fetch)
	m.interval = 5 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		m.run(ctx)
		close(done)
	}()

	<-polls
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("run did not return after the context was cancelled")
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
