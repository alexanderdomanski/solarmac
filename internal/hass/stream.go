package hass

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// handshakeTimeout bounds the auth exchange, which must not hang before the read loop
// with its own watchdog takes over.
const handshakeTimeout = 15 * time.Second

// readLimit caps a single websocket message. The initial state snapshot carries every
// subscribed entity with its attributes, which exceeds the library's 32 KiB default on
// any real installation.
const readLimit = 8 << 20

// subscriptionID is the request ID used for the entity subscription. The client issues
// one subscription per connection, so a fixed ID is enough; ping uses its own.
const subscriptionID = 1

// FatalError marks a failure that retrying cannot fix, such as a rejected access token.
// The caller uses it to stop reconnecting instead of hammering the instance.
type FatalError struct {
	Reason string
}

// Error implements error.
func (e *FatalError) Error() string {
	return e.Reason
}

// websocketURL turns a Home Assistant base URL into its websocket endpoint.
func websocketURL(baseURL string) string {
	switch {
	case strings.HasPrefix(baseURL, "https://"):
		return "wss://" + strings.TrimPrefix(baseURL, "https://") + "/api/websocket"
	case strings.HasPrefix(baseURL, "http://"):
		return "ws://" + strings.TrimPrefix(baseURL, "http://") + "/api/websocket"
	default:
		// Already a websocket URL, as used by the tests.
		return strings.TrimSuffix(baseURL, "/") + "/api/websocket"
	}
}

// OnMissing is called once per connection with the entities Home Assistant did not
// report. Subscribing to an unknown entity succeeds silently and the entity is simply
// absent from the initial state, so without this a typo in a configured entity would
// show an empty value forever with nothing in the log.
type OnMissing func(entities []string)

// wsMessage is an envelope for everything the server sends.
type wsMessage struct {
	ID      int             `json:"id"`
	Type    string          `json:"type"`
	Success *bool           `json:"success"`
	Error   *wsError        `json:"error"`
	Event   json.RawMessage `json:"event"`
	Message string          `json:"message"`
}

// wsError is the error object of a failed command.
type wsError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// entitiesEvent is the compressed state event of subscribe_entities.
// Home Assistant abbreviates aggressively: a for added, c for changed, r for removed.
type entitiesEvent struct {
	Added   map[string]compressedState `json:"a"`
	Changed map[string]stateDelta      `json:"c"`
	Removed []string                   `json:"r"`
}

// compressedState is a full state as sent in the initial snapshot.
type compressedState struct {
	State      string         `json:"s"`
	Attributes map[string]any `json:"a"`
}

// stateDelta carries the fields that changed. Plus holds new or updated values, Minus
// names attributes that were removed.
type stateDelta struct {
	Plus  *compressedState   `json:"+"`
	Minus *removedAttributes `json:"-"`
}

// removedAttributes names attributes that no longer exist.
type removedAttributes struct {
	Attributes []string `json:"a"`
}

// Subscribe streams the state of the given entities until ctx is done or the connection
// fails. onUpdate is called with the complete state map after every change, so callers
// never have to merge deltas themselves.
//
// Subscribe does not reconnect. It returns the reason it stopped, which lets the caller
// decide between retrying and giving up — an invalid token, for instance, is not worth
// retrying and is reported as a fatal error.
func (c *Client) Subscribe(ctx context.Context, entities []string, onUpdate func(map[string]State)) error {
	conn, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.CloseNow()

	if err := c.handshake(ctx, conn); err != nil {
		return err
	}
	if err := subscribe(ctx, conn, entities); err != nil {
		return err
	}

	// The watchdog cancels this context when the connection stops answering, which makes
	// the blocked read return so Subscribe can report the real reason.
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	pongs := make(chan struct{}, 1)
	watchdog := make(chan error, 1)

	go c.watchPing(streamCtx, conn, pongs, func(err error) {
		select {
		case watchdog <- err:
		default:
		}
		cancel()
	})

	err = c.stream(streamCtx, conn, entities, onUpdate, pongs)

	select {
	case pingErr := <-watchdog:
		return pingErr
	default:
		return err
	}
}

// dial opens the websocket connection.
func (c *Client) dial(ctx context.Context) (*websocket.Conn, error) {
	endpoint := websocketURL(c.baseURL)

	conn, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: c.http})
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", endpoint, err)
	}

	// Home Assistant sends whole state maps; the default read limit is too small.
	conn.SetReadLimit(readLimit)

	return conn, nil
}

// handshake performs the auth exchange. An invalid token is fatal: repeating it cannot
// make it valid, and Home Assistant counts failed attempts towards an address ban.
func (c *Client) handshake(ctx context.Context, conn *websocket.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()

	first, err := read(ctx, conn)
	if err != nil {
		return fmt.Errorf("read greeting: %w", err)
	}
	if first.Type != "auth_required" {
		return fmt.Errorf("unexpected greeting %q", first.Type)
	}

	if err := write(ctx, conn, map[string]any{"type": "auth", "access_token": c.token}); err != nil {
		return fmt.Errorf("send credentials: %w", err)
	}

	result, err := read(ctx, conn)
	if err != nil {
		return fmt.Errorf("read auth result: %w", err)
	}

	switch result.Type {
	case "auth_ok":
		return nil
	case "auth_invalid":
		return &FatalError{Reason: fmt.Sprintf("home assistant rejected the access token: %s", result.Message)}
	default:
		return fmt.Errorf("unexpected auth result %q", result.Type)
	}
}

// subscribe registers the entity subscription and waits for its acknowledgement.
func subscribe(ctx context.Context, conn *websocket.Conn, entities []string) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()

	err := write(ctx, conn, map[string]any{
		"id":         subscriptionID,
		"type":       "subscribe_entities",
		"entity_ids": entities,
	})
	if err != nil {
		return fmt.Errorf("send subscription: %w", err)
	}

	for {
		msg, err := read(ctx, conn)
		if err != nil {
			return fmt.Errorf("read subscription result: %w", err)
		}
		if msg.Type != "result" {
			continue
		}
		if msg.Success == nil || !*msg.Success {
			return fmt.Errorf("home assistant rejected the subscription: %s", msg.Error.text())
		}

		return nil
	}
}

// text renders an error object for a message.
func (e *wsError) text() string {
	if e == nil {
		return "no reason given"
	}

	return fmt.Sprintf("%s (%s)", e.Message, e.Code)
}

// stream reads events and reports the merged state after every change. It also forwards
// pongs to the watchdog, because it owns the connection's only reader.
func (c *Client) stream(ctx context.Context, conn *websocket.Conn, entities []string, onUpdate func(map[string]State), pongs chan<- struct{}) error {
	states := map[string]State{}
	reportedMissing := false

	for {
		msg, err := read(ctx, conn)
		if err != nil {
			return fmt.Errorf("read event: %w", err)
		}

		if msg.Type == "pong" {
			select {
			case pongs <- struct{}{}:
			default:
			}

			continue
		}

		if msg.Type != "event" || msg.ID != subscriptionID {
			continue
		}

		var event entitiesEvent
		if err := json.Unmarshal(msg.Event, &event); err != nil {
			return fmt.Errorf("decode event: %w", err)
		}

		merge(states, event)
		onUpdate(states)

		// The initial snapshot is the only place where absent entities can be spotted.
		if !reportedMissing && len(event.Added) > 0 {
			reportedMissing = true
			if names := missing(entities, states); len(names) > 0 && c.OnMissing != nil {
				c.OnMissing(names)
			}
		}
	}
}

// merge applies one event to the state map.
func merge(states map[string]State, event entitiesEvent) {
	for id, added := range event.Added {
		states[id] = State{
			EntityID:   id,
			State:      added.State,
			Attributes: added.Attributes,
		}
	}

	for id, delta := range event.Changed {
		current := states[id]
		current.EntityID = id

		if delta.Plus != nil {
			if delta.Plus.State != "" {
				current.State = delta.Plus.State
			}
			// Attributes arrive in full with the initial state and only partially in a
			// delta, so they are merged rather than replaced.
			if len(delta.Plus.Attributes) > 0 {
				if current.Attributes == nil {
					current.Attributes = map[string]any{}
				}
				for k, v := range delta.Plus.Attributes {
					current.Attributes[k] = v
				}
			}
		}

		if delta.Minus != nil {
			for _, key := range delta.Minus.Attributes {
				delete(current.Attributes, key)
			}
		}

		states[id] = current
	}

	for _, id := range event.Removed {
		delete(states, id)
	}
}

// missing returns the requested entities that Home Assistant did not report, sorted so
// the log line is stable.
func missing(requested []string, states map[string]State) []string {
	var names []string

	for _, id := range requested {
		if _, ok := states[id]; !ok {
			names = append(names, id)
		}
	}

	sort.Strings(names)

	return names
}

// read receives and decodes one message.
func read(ctx context.Context, conn *websocket.Conn) (wsMessage, error) {
	_, data, err := conn.Read(ctx)
	if err != nil {
		return wsMessage{}, err
	}

	var msg wsMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return wsMessage{}, fmt.Errorf("decode message: %w", err)
	}

	return msg, nil
}

// write encodes and sends one message.
func write(ctx context.Context, conn *websocket.Conn, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	return conn.Write(ctx, websocket.MessageText, data)
}
