package hass

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestKeepaliveDefaults(t *testing.T) {
	// A premature verdict tears down a healthy connection, so the pong timeout is
	// generous: at most ninety seconds pass before a dead connection is noticed.
	if defaultPingInterval != 30*time.Second {
		t.Errorf("defaultPingInterval = %v, want 30s", defaultPingInterval)
	}
	if defaultPingTimeout != 60*time.Second {
		t.Errorf("defaultPingTimeout = %v, want 60s", defaultPingTimeout)
	}
	if worst := defaultPingInterval + defaultPingTimeout; worst > 90*time.Second {
		t.Errorf("worst case detection takes %v, want at most 90s", worst)
	}
}

func TestBackoffGrowsAndIsCapped(t *testing.T) {
	b := backoff{min: 100 * time.Millisecond, max: time.Second}

	var seen []time.Duration
	for i := 0; i < 8; i++ {
		seen = append(seen, b.next())
	}

	// Doubling, with jitter never exceeding the nominal value or dropping below half.
	nominal := []time.Duration{
		100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond,
		800 * time.Millisecond, time.Second, time.Second, time.Second, time.Second,
	}

	for i, got := range seen {
		low, high := nominal[i]/2, nominal[i]
		if got < low || got > high {
			t.Errorf("attempt %d waited %v, want between %v and %v", i+1, got, low, high)
		}
	}
}

func TestBackoffResets(t *testing.T) {
	b := backoff{min: 100 * time.Millisecond, max: time.Second}

	for i := 0; i < 5; i++ {
		b.next()
	}
	b.reset()

	if got := b.next(); got > 100*time.Millisecond {
		t.Errorf("after reset the first wait was %v, want at most the minimum", got)
	}
}

func TestStreamReconnectsAfterADrop(t *testing.T) {
	// The server sends the initial state and then hangs up, twice.
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}, closeAfterEvents: true}
	server := fake.serve(t)
	defer server.Close()

	client := New(wsURL(server), testToken)
	client.Backoff = backoff{min: time.Millisecond, max: 5 * time.Millisecond}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := newCollector()
	go client.Stream(ctx, []string{"sensor.pv"}, c.onUpdate, nil)

	// Three deliveries can only happen if the client reconnected twice.
	c.wait(t, 3)

	if got := fake.connections(); got < 3 {
		t.Errorf("connections = %d, want at least 3", got)
	}
}

func TestStreamStopsOnAFatalError(t *testing.T) {
	fake := &fakeHA{authOK: false}
	server := fake.serve(t)
	defer server.Close()

	client := New(wsURL(server), testToken)
	client.Backoff = backoff{min: time.Millisecond, max: 5 * time.Millisecond}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var reported []error
	err := client.Stream(ctx, []string{"sensor.pv"}, func(map[string]State) {}, func(e error) {
		reported = append(reported, e)
	})

	if err == nil {
		t.Fatal("Stream should return the fatal error instead of retrying")
	}

	var fatal *FatalError
	if !errors.As(err, &fatal) {
		t.Errorf("error = %v, want a FatalError", err)
	}
	// One attempt only: a rejected token counts towards Home Assistant's ban threshold.
	if got := fake.connections(); got != 1 {
		t.Errorf("connections = %d, want exactly 1", got)
	}
}

func TestStreamReportsEveryFailure(t *testing.T) {
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}, closeAfterEvents: true}
	server := fake.serve(t)
	defer server.Close()

	client := New(wsURL(server), testToken)
	client.Backoff = backoff{min: time.Millisecond, max: 5 * time.Millisecond}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	failures := make(chan error, 8)
	c := newCollector()
	go client.Stream(ctx, []string{"sensor.pv"}, c.onUpdate, func(e error) {
		select {
		case failures <- e:
		default:
		}
	})

	select {
	case err := <-failures:
		if err == nil {
			t.Error("a dropped connection should be reported")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no failure was reported")
	}
}

func TestStreamReturnsWhenTheContextEnds(t *testing.T) {
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}}
	server := fake.serve(t)
	defer server.Close()

	client := New(wsURL(server), testToken)
	client.Backoff = backoff{min: time.Millisecond, max: 5 * time.Millisecond}

	ctx, cancel := context.WithCancel(context.Background())

	c := newCollector()
	done := make(chan error, 1)
	go func() { done <- client.Stream(ctx, []string{"sensor.pv"}, c.onUpdate, nil) }()

	c.wait(t, 1)
	cancel()

	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("Stream returned %v, want nil or context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stream did not return after the context was cancelled")
	}
}

func TestSubscribeReconnectsWhenPingGoesUnanswered(t *testing.T) {
	// A connection can die without a read error, which is exactly what happens when a
	// Mac wakes from sleep. Only an unanswered ping reveals it.
	fake := &fakeHA{authOK: true, answerPing: false, events: []string{addEvent}}
	server := fake.serve(t)
	defer server.Close()

	client := New(wsURL(server), testToken)
	client.Backoff = backoff{min: time.Millisecond, max: 5 * time.Millisecond}
	client.PingInterval = 30 * time.Millisecond
	client.PingTimeout = 30 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := newCollector()
	go client.Stream(ctx, []string{"sensor.pv"}, c.onUpdate, nil)

	// Two deliveries require the watchdog to have torn the first connection down.
	c.wait(t, 2)

	if got := fake.connections(); got < 2 {
		t.Errorf("connections = %d, want the watchdog to force a reconnect", got)
	}
}
