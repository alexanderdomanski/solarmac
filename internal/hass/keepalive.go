package hass

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/coder/websocket"
)

// Defaults for the keepalive behaviour. The pong timeout is deliberately generous: a
// premature verdict tears down a healthy connection, and the cost of waiting is only a
// slightly later reconnect. With these values a dead connection is noticed after at most
// ninety seconds.
const (
	defaultPingInterval = 30 * time.Second
	defaultPingTimeout  = 60 * time.Second
	defaultBackoffMin   = time.Second
	defaultBackoffMax   = 30 * time.Second
)

// pingID is the request ID used for keepalive pings, kept apart from subscriptionID.
const pingID = 2

// backoff produces growing waits between connection attempts.
type backoff struct {
	min     time.Duration
	max     time.Duration
	attempt int
}

// next returns the wait before the next attempt. The wait doubles up to max and carries
// jitter, so several clients that lost the same instance do not reconnect in lockstep.
func (b *backoff) next() time.Duration {
	if b.min <= 0 {
		b.min = defaultBackoffMin
	}
	if b.max <= 0 {
		b.max = defaultBackoffMax
	}

	wait := b.min << min(b.attempt, 16)
	if wait > b.max || wait <= 0 {
		wait = b.max
	}
	b.attempt++

	// Jitter downwards only, so the nominal value stays the ceiling.
	half := wait / 2

	return half + time.Duration(rand.Int64N(int64(half)+1))
}

// reset returns to the shortest wait after a successful connection.
func (b *backoff) reset() {
	b.attempt = 0
}

// Stream keeps a subscription alive until ctx is done or a failure turns out to be
// permanent. onUpdate receives the merged state after every change; onError, if set, is
// called for every failed attempt so the caller can surface the outage.
//
// The values a caller last saw stay valid across a reconnect: Stream does not clear them,
// because a menu bar showing slightly stale numbers with an ageing timestamp is more
// useful than one that blanks every time the wifi hiccups.
func (c *Client) Stream(ctx context.Context, entities []string, onUpdate func(map[string]State), onError func(error)) error {
	b := c.Backoff

	for {
		err := c.Subscribe(ctx, entities, onUpdate)

		if ctx.Err() != nil {
			return nil
		}

		var fatal *FatalError
		if errors.As(err, &fatal) {
			if onError != nil {
				onError(err)
			}

			return err
		}

		if onError != nil {
			onError(err)
		}

		wait := b.next()

		select {
		case <-time.After(wait):
			// The connection succeeded long enough to matter, so start over from the
			// shortest wait next time it drops.
			b.reset()
		case <-ctx.Done():
			return nil
		}
	}
}

// watchPing sends an application-level ping at intervals and reports a failure when the
// pong does not arrive. A websocket can stay open after the peer is gone — a Mac waking
// from sleep is the common case — and then no read error ever appears. Without this the
// menu bar would show frozen values indefinitely.
//
// The ping goes through Home Assistant's own command layer rather than a protocol frame,
// because a protocol pong is answered by the web server and would still succeed while
// the instance itself is stuck. Pongs are observed by the read loop, which owns the only
// reader, and handed over on a channel.
func (c *Client) watchPing(ctx context.Context, conn *websocket.Conn, pongs <-chan struct{}, fail func(error)) {
	interval := c.PingInterval
	if interval <= 0 {
		interval = defaultPingInterval
	}
	timeout := c.PingTimeout
	if timeout <= 0 {
		timeout = defaultPingTimeout
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}

		// Discard a pong that arrived late, so it cannot satisfy this round.
		select {
		case <-pongs:
		default:
		}

		if err := write(ctx, conn, map[string]any{"id": pingID, "type": "ping"}); err != nil {
			if ctx.Err() == nil {
				fail(fmt.Errorf("keepalive ping could not be sent: %w", err))
			}

			return
		}

		select {
		case <-pongs:
			// Healthy, wait for the next tick.
		case <-time.After(timeout):
			if ctx.Err() == nil {
				fail(fmt.Errorf("no pong within %v, treating the connection as dead", timeout))
			}

			return
		case <-ctx.Done():
			return
		}
	}
}
