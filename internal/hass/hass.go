// Package hass provides a minimal read-only client for the Home Assistant REST API.
// Fetching individual entity states lets solarmac display arbitrary values from Home
// Assistant instead of scraping an inverter's status page directly.
package hass

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// States Home Assistant reports for entities that currently hold no value.
const (
	StateUnavailable = "unavailable"
	StateUnknown     = "unknown"
)

// defaultTimeout bounds a single request when the caller supplies no deadline.
const defaultTimeout = 10 * time.Second

// Client reads entity states from Home Assistant using a long-lived access token.
type Client struct {
	baseURL string
	token   string
	http    *http.Client

	// OnMissing, if set, is called once per subscription with the entities Home
	// Assistant does not know. See the OnMissing type for why this is needed.
	OnMissing OnMissing

	// Backoff controls the waits between reconnection attempts in Stream.
	Backoff backoff

	// PingInterval and PingTimeout configure the keepalive watchdog. Zero values fall
	// back to defaults.
	PingInterval time.Duration
	PingTimeout  time.Duration
}

// New returns a Client for a Home Assistant base URL such as "http://192.168.13.10:8123".
// Prefer an IP address over a .local name: mDNS resolution fails on many corporate VPNs.
func New(baseURL, token string) *Client {
	return NewWithClient(baseURL, token, &http.Client{Timeout: defaultTimeout})
}

// NewWithClient returns a Client using the supplied HTTP client, which allows tests to
// inject a transport and callers to control timeouts and connection pooling.
func NewWithClient(baseURL, token string, hc *http.Client) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    hc,
	}
}

// State is the state of a single Home Assistant entity.
type State struct {
	EntityID   string         `json:"entity_id"`
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
}

// Unit returns the unit_of_measurement attribute, or an empty string when it is absent
// or not a string.
func (s State) Unit() string {
	return s.stringAttr("unit_of_measurement")
}

// FriendlyName returns the friendly_name attribute, or an empty string when it is absent
// or not a string.
func (s State) FriendlyName() string {
	return s.stringAttr("friendly_name")
}

// Available reports whether the entity currently holds a usable value.
func (s State) Available() bool {
	switch s.State {
	case "", StateUnavailable, StateUnknown:
		return false
	default:
		return true
	}
}

// stringAttr reads a string attribute, tolerating missing keys and non-string values.
// Attributes are untyped JSON, so a type assertion is the only safe access path.
func (s State) stringAttr(key string) string {
	value, ok := s.Attributes[key].(string)
	if !ok {
		return ""
	}
	return value
}

// State fetches one entity via GET /api/states/<entity_id>.
// The context bounds the request so a hanging Home Assistant cannot stall the poller.
func (c *Client) State(ctx context.Context, entityID string) (State, error) {
	var state State
	if err := c.get(ctx, "/api/states/"+url.PathEscape(entityID), entityID, &state); err != nil {
		return State{}, err
	}

	return state, nil
}

// States fetches every entity via GET /api/states. The response covers the whole
// instance and can be large, so this serves one-off discovery in the setup wizard
// rather than polling.
func (c *Client) States(ctx context.Context) ([]State, error) {
	var states []State
	if err := c.get(ctx, "/api/states", "all entities", &states); err != nil {
		return nil, err
	}

	return states, nil
}

// get performs an authenticated GET and decodes the JSON body into out.
// subject names what was requested and appears only in error messages.
func (c *Client) get(ctx context.Context, path, subject string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("build request for %s: %w", subject, err)
	}

	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("request state of %s: %w", subject, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		// Proceed to decoding.
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("home assistant rejected the access token (status %d)", resp.StatusCode)
	case http.StatusNotFound:
		return fmt.Errorf("entity %s does not exist in home assistant", subject)
	default:
		return fmt.Errorf("unexpected status code %d for %s", resp.StatusCode, subject)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode state of %s: %w", subject, err)
	}

	return nil
}
