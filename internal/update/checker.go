package update

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// State is what the Checker last found out.
type State struct {
	// Current is the running version.
	Current string `json:"current"`
	// Checked is true once a lookup has succeeded since checking was
	// turned on.
	Checked bool `json:"checked"`
	// Latest and URL are the latest release's tag and release notes; empty
	// until Checked.
	Latest string `json:"latest,omitempty"`
	URL    string `json:"url,omitempty"`
	// Available is true when Latest is newer than Current (see Newer).
	Available bool `json:"available"`
}

// Checker looks up the latest release in the background, so that asking
// for it never waits on GitHub (D14).
type Checker struct {
	Client  *Client
	Current string
	// Interval is the time between lookups, 6 hours if zero;
	// RetryInterval the time after a failed one, 30 minutes if zero.
	Interval      time.Duration
	RetryInterval time.Duration

	mu     sync.Mutex
	state  State
	failed bool // the last lookup failed; logged once
}

// lookupTimeout bounds one lookup.
const lookupTimeout = 30 * time.Second

// State returns the last result. It is safe to call from any goroutine.
func (c *Checker) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.state
	s.Current = c.Current
	return s
}

// Run looks up the latest release while the last value from enabled is
// true: right away, then every Interval. A false clears the result and
// stops the lookups. Run returns when ctx is done or enabled is closed.
func (c *Checker) Run(ctx context.Context, enabled <-chan bool) {
	timer := time.NewTimer(0)
	timer.Stop()
	defer timer.Stop()
	on := false
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-enabled:
			if !ok {
				return
			}
			if e == on {
				continue
			}
			on = e
			if on {
				timer.Reset(0)
			} else {
				timer.Stop()
				c.mu.Lock()
				c.state, c.failed = State{}, false
				c.mu.Unlock()
			}
		case <-timer.C:
			if on {
				timer.Reset(c.check(ctx))
			}
		}
	}
}

// check does one lookup and returns the time until the next one.
func (c *Checker) check(ctx context.Context) time.Duration {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	r, err := c.Client.Latest(ctx)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if context.Cause(ctx) == context.Canceled {
			return c.retryInterval() // picontrol is stopping; nothing to log
		}
		// Keep the last good result; log only the first of a run of failures.
		if !c.failed {
			slog.Warn("looking for a new version failed; trying again later", "err", err)
			c.failed = true
		}
		return c.retryInterval()
	}
	c.failed = false
	available := Newer(r.Tag, c.Current)
	if available && r.Tag != c.state.Latest {
		slog.Info("a new version is available", "version", r.Tag, "running", c.Current, "notes", r.URL)
	}
	c.state = State{Checked: true, Latest: r.Tag, URL: r.URL, Available: available}
	return c.interval()
}

func (c *Checker) interval() time.Duration {
	if c.Interval > 0 {
		return c.Interval
	}
	return 6 * time.Hour
}

func (c *Checker) retryInterval() time.Duration {
	if c.RetryInterval > 0 {
		return c.RetryInterval
	}
	return 30 * time.Minute
}
