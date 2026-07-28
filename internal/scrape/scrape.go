// Package scrape reads values from an HTML status page. It knows nothing about any
// particular inverter: the caller supplies the regular expressions, so the same code
// serves a Deye or Solarman stick as well as any other device with a status page.
package scrape

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

// defaultTimeout bounds a single request when the caller supplies no deadline.
const defaultTimeout = 10 * time.Second

// Client fetches a status page, optionally with basic authentication.
type Client struct {
	url      string
	username string
	password string
	http     *http.Client
}

// New returns a Client for the given status page URL.
func New(url, username, password string) *Client {
	return NewWithClient(url, username, password, &http.Client{Timeout: defaultTimeout})
}

// NewWithClient returns a Client using the supplied HTTP client, which allows tests to
// inject a transport and callers to control timeouts and connection pooling.
func NewWithClient(url, username, password string, hc *http.Client) *Client {
	return &Client{
		url:      url,
		username: username,
		password: password,
		http:     hc,
	}
}

// Fetch retrieves the status page. One request serves every configured pattern, so a
// poll costs a single round trip no matter how many values are displayed.
func (c *Client) Fetch(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return "", fmt.Errorf("build request for %s: %w", c.url, err)
	}

	if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("request %s: %w", c.url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status code %d for %s", resp.StatusCode, c.url)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", c.url, err)
	}

	return string(body), nil
}

// Extract returns the first capture group of the pattern's first match in body.
// It fails when the pattern does not match or carries no capture group; configuration
// loading rejects group-less patterns, but Extract stays defensive for direct callers.
func Extract(body string, re *regexp.Regexp) (string, error) {
	match := re.FindStringSubmatch(body)
	if len(match) < 2 {
		return "", fmt.Errorf("pattern %s found no value", re)
	}

	return match[1], nil
}
