package control

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/evdev"
)

// fakeInput is an input device fed by the test.
type fakeInput struct {
	events chan evdev.Event
	closed chan struct{}
	once   sync.Once
}

func newFakeInput() *fakeInput {
	return &fakeInput{events: make(chan evdev.Event), closed: make(chan struct{})}
}

func (f *fakeInput) Read() (evdev.Event, error) {
	select {
	case e := <-f.events:
		return e, nil
	case <-f.closed:
		return evdev.Event{}, errors.New("closed")
	}
}

func (f *fakeInput) Close() error { f.once.Do(func() { close(f.closed) }); return nil }

func (f *fakeInput) isClosed() bool {
	select {
	case <-f.closed:
		return true
	default:
		return false
	}
}

// buttonRig runs a Button on fakes. It is the Button's OLED too, and it
// records the OLED and Power calls in one list.
type buttonRig struct {
	t      *testing.T
	store  *config.Store
	b      *Button
	mu     sync.Mutex
	calls  []string
	devs   []*fakeInput
	openFn func() error // nil: opening works
	cancel context.CancelFunc
	done   chan struct{}
}

func (r *buttonRig) record(s string) { r.mu.Lock(); r.calls = append(r.calls, s); r.mu.Unlock() }
func (r *buttonRig) Next()           { r.record("next") }
func (r *buttonRig) Prev()           { r.record("prev") }
func (r *buttonRig) Wake()           { r.record("wake") }
func (r *buttonRig) ShowShutdown()   { r.record("shutdown_screen") }

func newButtonRig(t *testing.T, edit func(*config.Button)) *buttonRig {
	t.Helper()
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		if _, err := store.Update(func(c *config.Config) error { edit(&c.Button); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	r := &buttonRig{t: t, store: store}
	r.b = &Button{
		Find: func(name string) (string, error) {
			if name != "pwr_button" {
				return "", evdev.ErrNotFound
			}
			return "/dev/input/event0", nil
		},
		Open: func(path string) (InputDevice, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.openFn != nil {
				if err := r.openFn(); err != nil {
					return nil, err
				}
			}
			d := newFakeInput()
			r.devs = append(r.devs, d)
			return d, nil
		},
		OLED: r,
		Power: &Power{
			Exec: func(ctx context.Context, action string) error {
				r.record("power " + action)
				return nil
			},
			OLED:    r,
			Timeout: time.Second,
		},
		RetryInterval: 5 * time.Millisecond,
		DoubleClick:   30 * time.Millisecond,
		LongPress:     100 * time.Millisecond,
	}
	return r
}

func (r *buttonRig) start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan struct{})
	go func() { r.b.Run(ctx, r.store); close(r.done) }()
	r.t.Cleanup(r.stop)
}

func (r *buttonRig) stop() {
	if r.cancel != nil {
		r.cancel()
		<-r.done
		r.cancel = nil
	}
}

func (r *buttonRig) dev(i int) *fakeInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < len(r.devs) {
		return r.devs[i]
	}
	return nil
}

func (r *buttonRig) waitFor(what string, cond func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if cond() {
			return
		}
	}
	r.t.Fatal("timed out waiting for " + what)
}

// waitCalls waits until the recorded calls are want.
func (r *buttonRig) waitCalls(want ...string) {
	r.t.Helper()
	r.waitFor(fmt.Sprint(want), func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return slices.Equal(r.calls, want)
	})
}

func (r *buttonRig) key(d *fakeInput, value int32) {
	d.events <- evdev.Event{Type: evdev.EvKey, Code: evdev.KeyPower, Value: value}
	d.events <- evdev.Event{Type: evdev.EvSyn}
}

func (r *buttonRig) click(d *fakeInput) {
	r.key(d, evdev.Pressed)
	r.key(d, evdev.Released)
}

func TestButtonGesturesRunActions(t *testing.T) {
	r := newButtonRig(t, nil)
	r.start()
	r.waitFor("open", func() bool { return r.dev(0) != nil })
	d := r.dev(0)

	r.click(d)
	r.waitCalls("next")

	r.click(d)
	r.click(d)
	r.waitCalls("next", "prev")

	r.key(d, evdev.Pressed)
	r.waitCalls("next", "prev", "shutdown_screen")
	r.key(d, evdev.Released) // Power shows the screen again, which is harmless
	r.waitCalls("next", "prev", "shutdown_screen", "shutdown_screen", "power poweroff")
}

func TestButtonActionMapping(t *testing.T) {
	r := newButtonRig(t, func(b *config.Button) {
		b.Actions["click"] = "none"
		b.Actions["double_click"] = "reboot"
	})
	r.start()
	r.waitFor("open", func() bool { return r.dev(0) != nil })
	d := r.dev(0)

	r.click(d)
	time.Sleep(60 * time.Millisecond) // past the double click window
	r.click(d)
	r.click(d)
	r.waitCalls("shutdown_screen", "power reboot")
}

func TestButtonPowerFailureWakesDisplay(t *testing.T) {
	r := newButtonRig(t, nil)
	r.b.Power.Exec = func(ctx context.Context, action string) error {
		r.record("power " + action)
		return errors.New("access denied")
	}
	r.start()
	r.waitFor("open", func() bool { return r.dev(0) != nil })
	d := r.dev(0)

	r.key(d, evdev.Pressed)
	r.waitCalls("shutdown_screen")
	r.key(d, evdev.Released)
	r.waitCalls("shutdown_screen", "shutdown_screen", "power poweroff", "wake")
}

func TestButtonGrabbedElsewhere(t *testing.T) {
	r := newButtonRig(t, nil)
	tries := 0
	r.openFn = func() error {
		tries++
		if tries < 3 {
			return fmt.Errorf("/dev/input/event0: %w", evdev.ErrGrabbed)
		}
		return nil
	}
	r.start()
	r.waitFor("open after retries", func() bool { return r.dev(0) != nil })
	r.mu.Lock()
	n := tries
	r.mu.Unlock()
	if n != 3 {
		t.Errorf("opened after %d tries, want 3", n)
	}
	r.click(r.dev(0))
	r.waitCalls("next")
}

func TestButtonDisableAndReadError(t *testing.T) {
	r := newButtonRig(t, nil)
	r.start()
	r.waitFor("open", func() bool { return r.dev(0) != nil })

	if _, err := r.store.Update(func(c *config.Config) error { c.Button.Enable = false; return nil }); err != nil {
		t.Fatal(err)
	}
	r.waitFor("close on disable", r.dev(0).isClosed)
	time.Sleep(20 * time.Millisecond)
	if r.dev(1) != nil {
		t.Fatal("opened again while disabled")
	}

	if _, err := r.store.Update(func(c *config.Config) error { c.Button.Enable = true; return nil }); err != nil {
		t.Fatal(err)
	}
	r.waitFor("open on enable", func() bool { return r.dev(1) != nil })

	r.dev(1).Close() // as if the device went away: Read fails
	r.waitFor("open after a read error", func() bool { return r.dev(2) != nil })
	r.click(r.dev(2))
	r.waitCalls("next")
}

func TestButtonStopClosesDevice(t *testing.T) {
	r := newButtonRig(t, nil)
	r.start()
	r.waitFor("open", func() bool { return r.dev(0) != nil })
	r.key(r.dev(0), evdev.Pressed) // a press in progress doesn't hold up the stop
	r.stop()
	if !r.dev(0).isClosed() {
		t.Error("device still open after Run returned")
	}
}

func TestButtonToggles(t *testing.T) {
	for _, tc := range []struct {
		action string
		enable func(config.Config) bool
	}{
		{"leds_toggle", func(c config.Config) bool { return c.LEDs.Enable }},
		{"oled_toggle", func(c config.Config) bool { return c.OLED.Enable }},
	} {
		t.Run(tc.action, func(t *testing.T) {
			r := newButtonRig(t, func(b *config.Button) { b.Actions["click"] = tc.action })
			if !tc.enable(r.store.Get()) {
				t.Fatal("off by default")
			}
			r.start()
			r.waitFor("open", func() bool { return r.dev(0) != nil })
			d := r.dev(0)

			r.click(d)
			r.waitFor("off", func() bool { return !tc.enable(r.store.Get()) })
			r.click(d)
			r.waitFor("on", func() bool { return tc.enable(r.store.Get()) })
		})
	}
}

func TestButtonTogglesLEDsAndOLED(t *testing.T) {
	r := newButtonRig(t, func(b *config.Button) { b.Actions["click"] = "leds_oled_toggle" })
	state := func() string {
		c := r.store.Get()
		return fmt.Sprintf("leds=%v oled=%v", c.LEDs.Enable, c.OLED.Enable)
	}
	r.start()
	r.waitFor("open", func() bool { return r.dev(0) != nil })
	d := r.dev(0)

	r.click(d) // both on: both go off
	r.waitFor("both off", func() bool { return state() == "leds=false oled=false" })
	r.click(d) // both off: both go on
	r.waitFor("both on", func() bool { return state() == "leds=true oled=true" })

	// One on: both go off.
	if _, err := r.store.Update(func(c *config.Config) error { c.LEDs.Enable = false; return nil }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond) // past the double click window
	r.click(d)
	r.waitFor("both off again", func() bool { return state() == "leds=false oled=false" })
}
