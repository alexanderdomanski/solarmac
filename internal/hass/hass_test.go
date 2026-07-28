package hass

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testToken = "test-token"

// stateHandler serves a fixed JSON body for authenticated requests and records the
// escaped request path so tests can assert how the entity ID was encoded.
func stateHandler(t *testing.T, status int, body string, gotPath *string) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		if gotPath != nil {
			*gotPath = r.URL.EscapedPath()
		}

		if got := r.Header.Get("Authorization"); got != "Bearer "+testToken {
			t.Errorf("Authorization = %q, want bearer token", got)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestClientState(t *testing.T) {
	const body = `{
		"entity_id": "sensor.haustechnik_pv_produktion",
		"state": "14038.0",
		"attributes": {
			"unit_of_measurement": "W",
			"friendly_name": "PV Produktion",
			"state_class": "measurement"
		}
	}`

	var path string
	server := httptest.NewServer(stateHandler(t, http.StatusOK, body, &path))
	defer server.Close()

	client := New(server.URL, testToken)
	state, err := client.State(context.Background(), "sensor.haustechnik_pv_produktion")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if want := "/api/states/sensor.haustechnik_pv_produktion"; path != want {
		t.Errorf("request path = %q, want %q", path, want)
	}
	if state.EntityID != "sensor.haustechnik_pv_produktion" {
		t.Errorf("EntityID = %q", state.EntityID)
	}
	if state.State != "14038.0" {
		t.Errorf("State = %q, want 14038.0", state.State)
	}
	if got := state.Unit(); got != "W" {
		t.Errorf("Unit() = %q, want W", got)
	}
	if got := state.FriendlyName(); got != "PV Produktion" {
		t.Errorf("FriendlyName() = %q, want PV Produktion", got)
	}
	if !state.Available() {
		t.Error("Available() = false, want true")
	}
}

func TestClientStateTrimsBaseURL(t *testing.T) {
	var path string
	server := httptest.NewServer(stateHandler(t, http.StatusOK, `{"state":"1"}`, &path))
	defer server.Close()

	// A trailing slash in the configured URL must not produce a double slash.
	client := New(server.URL+"/", testToken)
	if _, err := client.State(context.Background(), "sensor.x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if want := "/api/states/sensor.x"; path != want {
		t.Errorf("request path = %q, want %q", path, want)
	}
}

func TestClientStateEscapesEntityID(t *testing.T) {
	var path string
	server := httptest.NewServer(stateHandler(t, http.StatusOK, `{"state":"1"}`, &path))
	defer server.Close()

	client := New(server.URL, testToken)
	if _, err := client.State(context.Background(), "sensor.odd name/x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if want := "/api/states/sensor.odd%20name%2Fx"; path != want {
		t.Errorf("escaped path = %q, want %q", path, want)
	}
}

func TestClientStateErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantSubstr string
	}{
		{"unauthorized", http.StatusUnauthorized, `{}`, "token"},
		{"forbidden", http.StatusForbidden, `{}`, "token"},
		{"not found", http.StatusNotFound, `{}`, "does not exist"},
		{"server error", http.StatusInternalServerError, `{}`, "500"},
		{"malformed json", http.StatusOK, `{"state":`, "decode"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			client := New(server.URL, testToken)
			_, err := client.State(context.Background(), "sensor.x")
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantSubstr)
			}
		})
	}
}

func TestClientStateHonoursContext(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	client := New(server.URL, testToken)
	if _, err := client.State(ctx, "sensor.x"); err == nil {
		t.Fatal("expected an error when the context expires, got nil")
	}
}

func TestClientStates(t *testing.T) {
	const body = `[
		{"entity_id":"sensor.a","state":"1","attributes":{"unit_of_measurement":"W"}},
		{"entity_id":"sensor.b","state":"unavailable","attributes":{}},
		{"entity_id":"switch.c","state":"on"}
	]`

	var path string
	server := httptest.NewServer(stateHandler(t, http.StatusOK, body, &path))
	defer server.Close()

	client := New(server.URL, testToken)
	states, err := client.States(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if want := "/api/states"; path != want {
		t.Errorf("request path = %q, want %q", path, want)
	}
	if len(states) != 3 {
		t.Fatalf("len(states) = %d, want 3", len(states))
	}
	if states[0].Unit() != "W" {
		t.Errorf("states[0].Unit() = %q, want W", states[0].Unit())
	}
	if states[1].Available() {
		t.Error("an unavailable entity must not report itself as available")
	}
	if states[2].EntityID != "switch.c" {
		t.Errorf("states[2].EntityID = %q", states[2].EntityID)
	}
}

func TestClientStatesErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := New(server.URL, testToken)
	if _, err := client.States(context.Background()); err == nil {
		t.Fatal("expected an error for a rejected token")
	}
}

func TestStateAttributeHelpers(t *testing.T) {
	tests := []struct {
		name         string
		state        State
		wantUnit     string
		wantFriendly string
	}{
		{
			name:  "attributes missing",
			state: State{State: "1"},
		},
		{
			name:  "attributes empty",
			state: State{State: "1", Attributes: map[string]any{}},
		},
		{
			name: "attributes not strings",
			state: State{State: "1", Attributes: map[string]any{
				"unit_of_measurement": 42,
				"friendly_name":       nil,
			}},
		},
		{
			name: "attributes present",
			state: State{State: "1", Attributes: map[string]any{
				"unit_of_measurement": "kWh",
				"friendly_name":       "Ertrag heute",
			}},
			wantUnit:     "kWh",
			wantFriendly: "Ertrag heute",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.state.Unit(); got != tt.wantUnit {
				t.Errorf("Unit() = %q, want %q", got, tt.wantUnit)
			}
			if got := tt.state.FriendlyName(); got != tt.wantFriendly {
				t.Errorf("FriendlyName() = %q, want %q", got, tt.wantFriendly)
			}
		})
	}
}

func TestStateAvailable(t *testing.T) {
	tests := []struct {
		state string
		want  bool
	}{
		{"14038.0", true},
		{"On-grid", true},
		{"0", true},
		{"", false},
		{StateUnavailable, false},
		{StateUnknown, false},
	}

	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			if got := (State{State: tt.state}).Available(); got != tt.want {
				t.Errorf("Available() for %q = %v, want %v", tt.state, got, tt.want)
			}
		})
	}
}
