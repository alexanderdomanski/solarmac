package hass

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeHA speaks enough of the Home Assistant websocket protocol to exercise the client.
// Scripting the server rather than using a live instance keeps cases such as an invalid
// token testable — sending a bad token to a real instance counts towards its failed
// login attempts and can get the address banned.
type fakeHA struct {
	// authOK decides whether the handshake succeeds.
	authOK bool
	// subscribeErr makes the subscription fail.
	subscribeErr bool
	// events are sent after the subscription is acknowledged.
	events []string
	// answerPing controls whether ping is answered, for watchdog tests.
	answerPing bool
	// closeAfterEvents drops the connection once the scripted events are sent.
	closeAfterEvents bool

	mu       sync.Mutex
	received []map[string]any
	conns    int
}

// serve returns a test server speaking the protocol.
func (f *fakeHA) serve(t *testing.T) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		f.mu.Lock()
		f.conns++
		f.mu.Unlock()

		ctx := r.Context()

		send := func(payload string) error {
			return conn.Write(ctx, websocket.MessageText, []byte(payload))
		}

		if err := send(`{"type":"auth_required","ha_version":"2026.7.0"}`); err != nil {
			return
		}

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}

			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				return
			}

			f.mu.Lock()
			f.received = append(f.received, msg)
			f.mu.Unlock()

			switch msg["type"] {
			case "auth":
				if !f.authOK {
					_ = send(`{"type":"auth_invalid","message":"Invalid access token"}`)
					return
				}
				if err := send(`{"type":"auth_ok","ha_version":"2026.7.0"}`); err != nil {
					return
				}

			case "subscribe_entities":
				id := int(msg["id"].(float64))
				if f.subscribeErr {
					_ = send(`{"id":1,"type":"result","success":false,"error":{"code":"x","message":"nope"}}`)
					return
				}
				if err := send(`{"id":1,"type":"result","success":true,"result":null}`); err != nil {
					return
				}
				for _, event := range f.events {
					if err := send(strings.ReplaceAll(event, "$ID", jsonInt(id))); err != nil {
						return
					}
				}
				if f.closeAfterEvents {
					return
				}

			case "ping":
				if !f.answerPing {
					continue
				}
				id := int(msg["id"].(float64))
				if err := send(`{"id":` + jsonInt(id) + `,"type":"pong"}`); err != nil {
					return
				}
			}
		}
	}))
}

// sent returns the messages the server received.
func (f *fakeHA) sent() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := make([]map[string]any, len(f.received))
	copy(out, f.received)

	return out
}

// connections returns how often a client connected.
func (f *fakeHA) connections() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.conns
}

// jsonInt renders an int for embedding in a JSON literal.
func jsonInt(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// wsURL turns a test server URL into a websocket URL.
func wsURL(server *httptest.Server) string {
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

// collector gathers the state maps a subscription delivers.
type collector struct {
	mu      sync.Mutex
	updates []map[string]State
	ch      chan struct{}
}

func newCollector() *collector {
	return &collector{ch: make(chan struct{}, 32)}
}

func (c *collector) onUpdate(states map[string]State) {
	c.mu.Lock()
	snapshot := make(map[string]State, len(states))
	for k, v := range states {
		snapshot[k] = v
	}
	c.updates = append(c.updates, snapshot)
	c.mu.Unlock()

	select {
	case c.ch <- struct{}{}:
	default:
	}
}

// wait blocks until at least n updates arrived.
func (c *collector) wait(t *testing.T, n int) {
	t.Helper()

	deadline := time.After(3 * time.Second)
	for {
		c.mu.Lock()
		got := len(c.updates)
		c.mu.Unlock()

		if got >= n {
			return
		}

		select {
		case <-c.ch:
		case <-deadline:
			t.Fatalf("waited for %d updates, got %d", n, got)
		}
	}
}

// last returns the most recent update.
func (c *collector) last() map[string]State {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.updates) == 0 {
		return nil
	}

	return c.updates[len(c.updates)-1]
}

const addEvent = `{"id":$ID,"type":"event","event":{"a":{
	"sensor.pv":{"s":"9646.0","a":{"unit_of_measurement":"W","friendly_name":"PV Produktion"},"lc":1785247411.9},
	"sensor.grid":{"s":"-8.435","a":{"unit_of_measurement":"kW","friendly_name":"Netz"},"lc":1785247411.9}
}}}`

func TestSubscribeDeliversTheInitialState(t *testing.T) {
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := newCollector()
	go New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv", "sensor.grid"}, c.onUpdate)

	c.wait(t, 1)
	states := c.last()

	if len(states) != 2 {
		t.Fatalf("states = %v, want two entities", states)
	}
	if states["sensor.pv"].State != "9646.0" {
		t.Errorf("pv state = %q", states["sensor.pv"].State)
	}
	if got := states["sensor.pv"].Unit(); got != "W" {
		t.Errorf("pv unit = %q, want W", got)
	}
	if got := states["sensor.grid"].FriendlyName(); got != "Netz" {
		t.Errorf("grid friendly name = %q, want Netz", got)
	}
	if states["sensor.pv"].EntityID != "sensor.pv" {
		t.Errorf("EntityID = %q, want it filled in from the map key", states["sensor.pv"].EntityID)
	}
}

func TestSubscribeSendsAuthAndSubscription(t *testing.T) {
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := newCollector()
	go New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv"}, c.onUpdate)
	c.wait(t, 1)

	sent := fake.sent()
	if len(sent) < 2 {
		t.Fatalf("server received %d messages, want auth and subscribe_entities", len(sent))
	}
	if sent[0]["type"] != "auth" || sent[0]["access_token"] != testToken {
		t.Errorf("first message = %v, want the auth handshake", sent[0])
	}
	if sent[1]["type"] != "subscribe_entities" {
		t.Errorf("second message = %v, want subscribe_entities", sent[1])
	}
	ids, ok := sent[1]["entity_ids"].([]any)
	if !ok || len(ids) != 1 || ids[0] != "sensor.pv" {
		t.Errorf("entity_ids = %v, want the configured entities", sent[1]["entity_ids"])
	}
}

func TestSubscribeMergesChanges(t *testing.T) {
	const change = `{"id":$ID,"type":"event","event":{"c":{
		"sensor.pv":{"+":{"s":"9371.0","lc":1785247435.5}}
	}}}`

	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent, change}}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := newCollector()
	go New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv", "sensor.grid"}, c.onUpdate)
	c.wait(t, 2)

	states := c.last()
	if states["sensor.pv"].State != "9371.0" {
		t.Errorf("pv state = %q, want the changed value", states["sensor.pv"].State)
	}
	// Attributes only arrive with the initial state, so a change must not drop them.
	if got := states["sensor.pv"].Unit(); got != "W" {
		t.Errorf("pv unit = %q, want the attribute to survive the delta", got)
	}
	if states["sensor.grid"].State != "-8.435" {
		t.Errorf("grid state = %q, want the untouched entity to stay", states["sensor.grid"].State)
	}
}

func TestSubscribeMergesAttributeChanges(t *testing.T) {
	const change = `{"id":$ID,"type":"event","event":{"c":{
		"sensor.pv":{"+":{"s":"1.0","a":{"unit_of_measurement":"kW"}}}
	}}}`

	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent, change}}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := newCollector()
	go New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv"}, c.onUpdate)
	c.wait(t, 2)

	if got := c.last()["sensor.pv"].Unit(); got != "kW" {
		t.Errorf("unit = %q, want the updated attribute", got)
	}
}

func TestSubscribeRemovesEntities(t *testing.T) {
	const remove = `{"id":$ID,"type":"event","event":{"r":["sensor.grid"]}}`

	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent, remove}}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := newCollector()
	go New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv", "sensor.grid"}, c.onUpdate)
	c.wait(t, 2)

	states := c.last()
	if _, ok := states["sensor.grid"]; ok {
		t.Error("a removed entity must disappear from the state map")
	}
	if _, ok := states["sensor.pv"]; !ok {
		t.Error("the remaining entity must stay")
	}
}

func TestSubscribeReportsEntitiesHomeAssistantDoesNotKnow(t *testing.T) {
	// A subscription for an unknown entity succeeds and the entity is silently absent,
	// so the client has to notice it. Otherwise a typo shows an empty value forever.
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var missing []string
	client := New(wsURL(server), testToken)
	client.OnMissing = func(entities []string) { missing = append([]string{}, entities...) }

	c := newCollector()
	go client.Subscribe(ctx, []string{"sensor.pv", "sensor.grid", "sensor.typo"}, c.onUpdate)
	c.wait(t, 1)

	// Give the callback a moment; it fires right after the initial state.
	deadline := time.Now().Add(2 * time.Second)
	for len(missing) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	if len(missing) != 1 || missing[0] != "sensor.typo" {
		t.Errorf("missing = %v, want [sensor.typo]", missing)
	}
}

func TestSubscribeFailsFatallyOnInvalidToken(t *testing.T) {
	fake := &fakeHA{authOK: false}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err := New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv"}, func(map[string]State) {})

	if err == nil {
		t.Fatal("expected an error for an invalid token")
	}
	if !strings.Contains(err.Error(), "token") {
		t.Errorf("error = %q, want it to name the token", err)
	}
	// Retrying a wrong token is pointless and counts towards Home Assistant's failed
	// login attempts, so exactly one connection must have been made.
	if got := fake.connections(); got != 1 {
		t.Errorf("connections = %d, want exactly 1", got)
	}
}

func TestSubscribeFailsWhenTheSubscriptionIsRejected(t *testing.T) {
	fake := &fakeHA{authOK: true, subscribeErr: true}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err := New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv"}, func(map[string]State) {})
	if err == nil {
		t.Fatal("expected an error when the subscription is rejected")
	}
}

func TestSubscribeReturnsWhenTheContextEnds(t *testing.T) {
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())

	c := newCollector()
	done := make(chan error, 1)
	go func() { done <- New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv"}, c.onUpdate) }()

	c.wait(t, 1)
	cancel()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Subscribe did not return after the context was cancelled")
	}
}

func TestSubscribeReturnsWhenTheConnectionDrops(t *testing.T) {
	fake := &fakeHA{authOK: true, answerPing: true, events: []string{addEvent}, closeAfterEvents: true}
	server := fake.serve(t)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c := newCollector()
	err := New(wsURL(server), testToken).Subscribe(ctx, []string{"sensor.pv"}, c.onUpdate)

	// Subscribe reports the drop; reconnecting is the caller's job.
	if err == nil {
		t.Fatal("expected an error when the connection drops")
	}
}
