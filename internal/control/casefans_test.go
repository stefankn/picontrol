package control

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/gpio"
)

// fakeLine records every value written and whether it was closed.
type fakeLine struct {
	mu     sync.Mutex
	values []bool
	closed bool
}

func (l *fakeLine) Set(on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return errors.New("closed")
	}
	l.values = append(l.values, on)
	return nil
}

func (l *fakeLine) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return nil
}

func (l *fakeLine) snapshot() ([]bool, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.values), l.closed
}

// rig runs CaseFans against fake lines and a settable step.
type rig struct {
	t     *testing.T
	store *config.Store
	cf    *CaseFans

	mu      sync.Mutex
	step    int
	stepErr error
	openErr error
	opened  []CaseFansConfig
	fans    []*fakeLine // one per open
	leds    []*fakeLine

	cancel context.CancelFunc
	done   chan struct{}
}

func newRig(t *testing.T, edit func(*config.Config)) *rig {
	t.Helper()
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		if _, err := store.Update(func(c *config.Config) error { edit(c); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	r := &rig{t: t, store: store}
	r.cf = &CaseFans{
		Step: func() (int, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.step, r.stepErr
		},
		Open: func(cfg CaseFansConfig) (gpio.Line, gpio.Line, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.openErr != nil {
				return nil, nil, r.openErr
			}
			r.opened = append(r.opened, cfg)
			fan := &fakeLine{values: []bool{true}} // opened high
			r.fans = append(r.fans, fan)
			if !cfg.LED {
				return fan, nil, nil
			}
			led := &fakeLine{values: []bool{true}}
			r.leds = append(r.leds, led)
			return fan, led, nil
		},
		Interval:      time.Millisecond,
		RetryInterval: 5 * time.Millisecond,
	}
	return r
}

func (r *rig) start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan struct{})
	go func() {
		r.cf.Run(ctx, r.store)
		close(r.done)
	}()
	r.t.Cleanup(r.stop)
}

func (r *rig) stop() {
	if r.cancel == nil {
		return
	}
	r.cancel()
	<-r.done
	r.cancel = nil
}

func (r *rig) setStep(step int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.step, r.stepErr = step, err
}

func (r *rig) fan(i int) *fakeLine {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i >= len(r.fans) {
		return nil
	}
	return r.fans[i]
}

// waitOn waits until the fans are known to be in state on.
func (r *rig) waitOn(want bool) {
	r.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if on, known := r.cf.On(); known && on == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	on, known := r.cf.On()
	r.t.Fatalf("On() = %v, known %v; want %v", on, known, want)
}

func setMode(t *testing.T, store *config.Store, mode int) {
	t.Helper()
	if _, err := store.Update(func(c *config.Config) error { c.Fan.CaseFanMode = mode; return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestCaseFansFollowStep(t *testing.T) {
	r := newRig(t, func(c *config.Config) { c.Fan.CaseFanMode = 3 })
	r.setStep(2, nil)
	r.start()

	r.waitOn(false)
	r.setStep(3, nil)
	r.waitOn(true)
	r.setStep(4, nil)
	time.Sleep(10 * time.Millisecond)
	r.setStep(2, nil)
	r.waitOn(false)
	r.stop()

	values, closed := r.fan(0).snapshot()
	// Opened high, off at step 2, on at 3 (not again at 4), off at 2, on at exit.
	if want := []bool{true, false, true, false, true}; !slices.Equal(values, want) {
		t.Errorf("writes = %v, want %v", values, want)
	}
	if !closed {
		t.Error("line not closed after Run")
	}
	if _, known := r.cf.On(); known {
		t.Error("On() still known after Run returned")
	}
}

func TestCaseFansModeZeroAlwaysOn(t *testing.T) {
	r := newRig(t, func(c *config.Config) { c.Fan.CaseFanMode = 0 })
	r.setStep(0, errors.New("no CPU fan"))
	r.start()
	r.waitOn(true)
	time.Sleep(10 * time.Millisecond)
	r.stop()
	if values, _ := r.fan(0).snapshot(); slices.Contains(values, false) {
		t.Errorf("fans were switched off in mode 0: %v", values)
	}
}

func TestCaseFansStepErrorMeansOn(t *testing.T) {
	r := newRig(t, func(c *config.Config) { c.Fan.CaseFanMode = 4 })
	r.setStep(0, nil)
	r.start()
	r.waitOn(false)
	r.setStep(0, errors.New("read failed"))
	r.waitOn(true)
	r.setStep(0, nil)
	r.waitOn(false)
}

func TestCaseFansModeChangeKeepsLines(t *testing.T) {
	r := newRig(t, func(c *config.Config) { c.Fan.CaseFanMode = 4 })
	r.setStep(2, nil)
	r.start()
	r.waitOn(false)

	setMode(t, r.store, 2)
	r.waitOn(true)
	r.mu.Lock()
	defer r.mu.Unlock()
	if n := len(r.opened); n != 1 {
		t.Errorf("lines opened %d times after a mode change, want 1", n)
	}
}

func TestCaseFansPinChangeReopens(t *testing.T) {
	r := newRig(t, func(c *config.Config) { c.Fan.CaseFanMode = 4 })
	r.setStep(0, nil)
	r.start()
	r.waitOn(false)

	if _, err := r.store.Update(func(c *config.Config) error { c.Fan.CaseFanPin = 16; return nil }); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for r.fan(1) == nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if r.fan(1) == nil {
		t.Fatal("lines not opened again after the pin changed")
	}
	r.waitOn(false)

	values, closed := r.fan(0).snapshot()
	if !closed || values[len(values)-1] != true {
		t.Errorf("old line: writes %v, closed %v; want switched on and closed", values, closed)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.opened[1].Pin != 16 {
		t.Errorf("reopened on pin %d, want 16", r.opened[1].Pin)
	}
}

func TestCaseFansRetryOpen(t *testing.T) {
	r := newRig(t, func(c *config.Config) { c.Fan.CaseFanMode = 4 })
	r.openErr = errors.New("device or resource busy")
	r.start()
	time.Sleep(20 * time.Millisecond)
	if _, known := r.cf.On(); known {
		t.Fatal("On() known without an open line")
	}
	r.mu.Lock()
	r.openErr = nil
	r.mu.Unlock()
	r.waitOn(false)
}

func TestCaseFansLED(t *testing.T) {
	for _, tc := range []struct {
		name     string
		detected bool
		cfg      *bool
		want     bool
	}{
		{"detected", true, nil, true},
		{"not on this HAT", false, nil, false},
		{"forced on", false, new(true), true},
		{"forced off", true, new(false), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, func(c *config.Config) {
				c.Fan.CaseFanMode = 2
				c.Hardware.FanLED = tc.cfg
			})
			r.cf.HasFanLED = tc.detected
			r.setStep(0, nil)
			r.start()
			r.waitOn(false)
			r.setStep(2, nil)
			r.waitOn(true)
			r.stop()

			r.mu.Lock()
			defer r.mu.Unlock()
			if got := len(r.leds) == 1; got != tc.want {
				t.Fatalf("fan LED opened: %v, want %v", got, tc.want)
			}
			if !tc.want {
				return
			}
			fan, _ := r.fans[0].snapshot()
			led, closed := r.leds[0].snapshot()
			if !slices.Equal(led, fan) || !closed {
				t.Errorf("LED writes %v (closed %v), fan writes %v", led, closed, fan)
			}
		})
	}
}
