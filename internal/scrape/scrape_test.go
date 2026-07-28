package scrape

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// statusPage mimics the JavaScript variables a Solarman-style stick exposes.
const statusPage = `
	var webdata_now_p = "1234.5";
	var webdata_today_e = "42.3";
	var webdata_total_e = "9999.9";
	var webdata_status = "Normal";
`

// authorisedHandler serves the status page to correctly authenticated requests only.
func authorisedHandler(t *testing.T) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "testuser" || pass != "testpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		_, _ = w.Write([]byte(statusPage))
	}
}

func TestClientFetch(t *testing.T) {
	server := httptest.NewServer(authorisedHandler(t))
	defer server.Close()

	body, err := New(server.URL, "testuser", "testpass").Fetch(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(body, "webdata_now_p") {
		t.Errorf("body does not look like the status page: %q", body)
	}
}

func TestClientFetchErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		user       string
		pass       string
		wantSubstr string
	}{
		{"wrong credentials", http.StatusUnauthorized, "wrong", "creds", "401"},
		{"server error", http.StatusInternalServerError, "testuser", "testpass", "500"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.status != http.StatusUnauthorized {
					w.WriteHeader(tt.status)
					return
				}
				authorisedHandler(t)(w, r)
			}))
			defer server.Close()

			_, err := New(server.URL, tt.user, tt.pass).Fetch(context.Background())
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantSubstr)
			}
		})
	}
}

func TestClientFetchHonoursContext(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	if _, err := New(server.URL, "testuser", "testpass").Fetch(ctx); err == nil {
		t.Fatal("expected an error when the context expires")
	}
}

func TestExtract(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		want    string
		wantErr bool
	}{
		{
			name:    "power",
			pattern: `var webdata_now_p = "([^"]+)";`,
			want:    "1234.5",
		},
		{
			name:    "daily energy",
			pattern: `var webdata_today_e = "([^"]+)";`,
			want:    "42.3",
		},
		{
			name:    "text value",
			pattern: `var webdata_status = "([^"]+)";`,
			want:    "Normal",
		},
		{
			name:    "first group wins when there are several",
			pattern: `var (webdata_now_p) = "([^"]+)";`,
			want:    "webdata_now_p",
		},
		{
			name:    "no match",
			pattern: `var webdata_absent = "([^"]+)";`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Extract(statusPage, regexp.MustCompile(tt.pattern))

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Extract() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractErrorNamesThePattern(t *testing.T) {
	_, err := Extract("nothing here", regexp.MustCompile(`value = "([^"]+)"`))
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), `value = "([^"]+)"`) {
		t.Errorf("error = %q, want it to quote the pattern that failed", err)
	}
}

func TestExtractRequiresACaptureGroup(t *testing.T) {
	// Configuration loading rejects such patterns, but the function must not panic.
	_, err := Extract(statusPage, regexp.MustCompile(`webdata_now_p`))
	if err == nil {
		t.Error("a pattern without a capture group cannot yield a value")
	}
}
