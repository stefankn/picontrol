package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.5.0", "v0.4.0", true},
		{"v0.4.0", "v0.4.0", false},
		{"v0.3.9", "v0.4.0", false},
		{"v1.0.0", "v0.99.99", true},
		{"v0.4.10", "v0.4.9", true},
		{"v0.5.0", "v0.4.0-3-gabc1234-dirty", true},
		{"v0.4.0", "v0.4.0-3-gabc1234", false},
		{"v0.4.0", "v0.4.0-dirty", false},
		{"v0.5.0", "dev", false},
		{"v0.5.0", "", false},
		{"nightly", "v0.4.0", false},
		{"v0.5", "v0.4.0", false},
		{"v0.5.0x", "v0.4.0", false},
		{"0.5.0", "v0.4.0", false},
	} {
		if got := Newer(tc.latest, tc.current); got != tc.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

// fakeLatest serves /releases/latest with the tag in *tag, or a 500 if
// it is empty.
type fakeLatest struct {
	mu    sync.Mutex
	tag   string
	calls int
}

func (f *fakeLatest) set(tag string) {
	f.mu.Lock()
	f.tag = tag
	f.mu.Unlock()
}

func (f *fakeLatest) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeLatest) client(t *testing.T) *Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		tag := f.tag
		f.mu.Unlock()
		if r.URL.Path != "/releases/latest" || tag == "" {
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(Release{Tag: tag, URL: "https://example.test/" + tag})
	}))
	t.Cleanup(srv.Close)
	return &Client{API: srv.URL, HTTP: srv.Client()}
}

// waitFor polls c.State until ok accepts it.
func waitFor(t *testing.T, c *Checker, what string, ok func(State) bool) State {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := c.State()
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; state %+v", what, s)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestChecker(t *testing.T) {
	gh := &fakeLatest{tag: "v0.5.0"}
	c := &Checker{Client: gh.client(t), Current: "v0.4.0", Interval: 20 * time.Millisecond, RetryInterval: 20 * time.Millisecond}
	if s := c.State(); s.Checked || s.Current != "v0.4.0" {
		t.Fatalf("State() before Run = %+v", s)
	}

	ctx, cancel := context.WithCancel(context.Background())
	enabled := make(chan bool, 1)
	done := make(chan struct{})
	go func() { c.Run(ctx, enabled); close(done) }()
	defer func() { cancel(); <-done }()

	if gh.count() != 0 {
		t.Fatal("looked up before being enabled")
	}
	enabled <- true
	s := waitFor(t, c, "a newer release", func(s State) bool { return s.Checked })
	if !s.Available || s.Latest != "v0.5.0" || s.URL != "https://example.test/v0.5.0" {
		t.Errorf("State() = %+v, want v0.5.0 available", s)
	}

	// A failed lookup keeps the last result.
	gh.set("")
	n := gh.count()
	for gh.count() < n+2 {
		time.Sleep(5 * time.Millisecond)
	}
	if s := c.State(); !s.Available || s.Latest != "v0.5.0" {
		t.Errorf("State() after a failed lookup = %+v, want the last result", s)
	}

	// The same release as the running one is not available.
	gh.set("v0.4.0")
	waitFor(t, c, "the same release", func(s State) bool { return s.Latest == "v0.4.0" && !s.Available })

	// Turning checking off clears the result and stops the lookups.
	enabled <- false
	waitFor(t, c, "a cleared result", func(s State) bool { return !s.Checked && s.Latest == "" })
	time.Sleep(30 * time.Millisecond)
	n = gh.count()
	time.Sleep(60 * time.Millisecond)
	if gh.count() != n {
		t.Errorf("looked up %d times while off", gh.count()-n)
	}

	// Turning it on again looks up right away.
	gh.set("v0.6.0")
	enabled <- true
	waitFor(t, c, "v0.6.0", func(s State) bool { return s.Latest == "v0.6.0" && s.Available })
}

func TestCheckerDevBuild(t *testing.T) {
	gh := &fakeLatest{tag: "v0.5.0"}
	c := &Checker{Client: gh.client(t), Current: "dev", Interval: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	enabled := make(chan bool, 1)
	enabled <- true
	done := make(chan struct{})
	go func() { c.Run(ctx, enabled); close(done) }()
	defer func() { cancel(); <-done }()

	s := waitFor(t, c, "a lookup", func(s State) bool { return s.Checked })
	if s.Available {
		t.Errorf("State() = %+v; a dev build should never see an update", s)
	}
}

func TestCheckerCheck(t *testing.T) {
	gh := &fakeLatest{tag: "v0.5.0"}
	c := &Checker{Client: gh.client(t), Current: "v0.4.0", Interval: time.Hour, RetryInterval: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	enabled := make(chan bool, 1)
	done := make(chan struct{})
	go func() { c.Run(ctx, enabled); close(done) }()
	defer func() { cancel(); <-done }()

	if _, err := c.Check(ctx); err != ErrCheckOff {
		t.Fatalf("Check() while off: %v, want ErrCheckOff", err)
	}
	if gh.count() != 0 {
		t.Fatal("looked up while off")
	}

	enabled <- true
	waitFor(t, c, "the first lookup", func(s State) bool { return s.Checked })

	// Within a minute of a good lookup, Check answers without asking.
	gh.set("v0.6.0")
	n := gh.count()
	if s, err := c.Check(ctx); err != nil || s.Latest != "v0.5.0" || gh.count() != n {
		t.Errorf("Check() right after a lookup = %+v, %v, %d lookups; want the last result, none", s, err, gh.count()-n)
	}

	// Later, it looks up now.
	c.mu.Lock()
	c.lastOK = time.Now().Add(-2 * recheckAfter)
	c.mu.Unlock()
	if s, err := c.Check(ctx); err != nil || s.Latest != "v0.6.0" || !s.Available {
		t.Errorf("Check() = %+v, %v; want v0.6.0 available", s, err)
	}

	// A failed lookup returns its error and keeps the last result.
	c.mu.Lock()
	c.lastOK = time.Time{}
	c.mu.Unlock()
	gh.set("")
	if s, err := c.Check(ctx); err == nil || s.Latest != "v0.6.0" {
		t.Errorf("Check() with GitHub failing = %+v, %v; want an error and the last result", s, err)
	}

	// A done context stops the wait.
	short, stop := context.WithCancel(ctx)
	stop()
	if _, err := c.Check(short); err != context.Canceled {
		t.Errorf("Check() with a done context: %v", err)
	}
}
