package control

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/evdev"
)

// InputDevice is an opened, grabbed input device, such as *evdev.Device.
// Close must end a Read blocked in another goroutine.
type InputDevice interface {
	Read() (evdev.Event, error)
	Close() error
}

// ButtonOLED is what the button's actions do to the display, such as *OLED.
type ButtonOLED interface {
	Next()
	Prev()
	Wake()
	ShowShutdown()
}

// buttonSettings is the part of the config the power button uses.
type buttonSettings struct {
	Enable  bool
	Device  string
	Actions map[string]string
}

// Button reads the Pi 5's power button and runs the configured action for
// each gesture. It holds the button's exclusive grab, so systemd-logind
// doesn't power off on every press. If the grab can't be had, the button
// is left alone, since logind would act on the same presses, and the grab
// is tried again later.
type Button struct {
	// Find returns the event node of the input device with this name.
	Find func(name string) (string, error)
	// Open opens and grabs the event node.
	Open func(path string) (InputDevice, error)
	OLED ButtonOLED
	// Power runs "poweroff" or "reboot", such as SystemPower.
	Power func(ctx context.Context, action string) error
	// RetryInterval is how often a device that couldn't be opened is
	// tried again; PowerTimeout how long Power may take.
	RetryInterval time.Duration
	PowerTimeout  time.Duration
	// DoubleClick and LongPress are the gesture timings (see Gestures).
	DoubleClick time.Duration
	LongPress   time.Duration

	powering atomic.Bool // a Power call is running
}

// NewButton returns a Button on the real input device.
func NewButton(display ButtonOLED, power func(ctx context.Context, action string) error) *Button {
	return &Button{
		Find: func(name string) (string, error) { return evdev.Find("/", name) },
		Open: func(path string) (InputDevice, error) {
			d, err := evdev.Open(path)
			if err != nil {
				return nil, err
			}
			return d, nil
		},
		OLED:          display,
		Power:         power,
		RetryInterval: 10 * time.Second,
		PowerTimeout:  30 * time.Second,
		DoubleClick:   250 * time.Millisecond,
		LongPress:     2 * time.Second,
	}
}

// SystemPower runs `systemctl poweroff` or `systemctl reboot`, which asks
// systemd-logind; a service that isn't root needs a polkit rule for it.
func SystemPower(ctx context.Context, action string) error {
	if action != "poweroff" && action != "reboot" {
		return fmt.Errorf("unknown power action %q", action)
	}
	out, err := exec.CommandContext(ctx, "systemctl", action).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("systemctl %s: %w: %s", action, err, msg)
		}
		return fmt.Errorf("systemctl %s: %w", action, err)
	}
	return nil
}

// Run reads the button until ctx is done, following the config in store.
// When it returns, the device is closed and its grab released.
func (b *Button) Run(ctx context.Context, store *config.Store) {
	cfgs := config.Watch(ctx, store, func(c config.Config) buttonSettings {
		return buttonSettings{
			Enable:  c.Button.Enable,
			Device:  c.Button.DeviceName,
			Actions: maps.Clone(c.Button.Actions),
		}
	})
	g := &Gestures{DoubleClick: b.DoubleClick, LongPress: b.LongPress}
	r := buttonRunner{b: b, cfg: <-cfgs, g: g}
	defer r.close()

	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		r.openIfDue(time.Now())
		timer.Reset(r.wait(time.Now()))
		var events <-chan evdev.Event
		var errs <-chan error
		if r.dev != nil {
			events, errs = r.dev.events, r.dev.errs
		}
		select {
		case <-ctx.Done():
			return
		case cfg, ok := <-cfgs:
			if !ok {
				return
			}
			r.apply(cfg)
		case e := <-events:
			r.event(e, time.Now())
		case err := <-errs:
			slog.Warn("reading the power button failed; opening it again", "err", err, "in", b.RetryInterval)
			r.close()
			r.retryAt = time.Now().Add(b.RetryInterval)
		case <-timer.C:
			for _, g := range r.g.Fire(time.Now()) {
				r.act(g)
			}
		}
	}
}

// buttonRunner is the state of one Run.
type buttonRunner struct {
	b   *Button
	cfg buttonSettings
	g   *Gestures
	dev *openDevice

	retryAt time.Time
	openErr string // last open error logged, so a retry doesn't repeat it
}

// openDevice is a grabbed device and the goroutine reading it.
type openDevice struct {
	dev    InputDevice
	events chan evdev.Event
	errs   chan error
	done   chan struct{}
}

func (r *buttonRunner) apply(cfg buttonSettings) {
	old := r.cfg
	r.cfg = cfg
	if cfg.Enable == old.Enable && cfg.Device == old.Device {
		return
	}
	if r.dev != nil {
		r.close()
		if !cfg.Enable {
			slog.Info("power button disabled; systemd-logind handles it again")
		}
	}
	r.retryAt, r.openErr = time.Time{}, ""
}

func (r *buttonRunner) openIfDue(now time.Time) {
	if !r.cfg.Enable || r.dev != nil || now.Before(r.retryAt) {
		return
	}
	dev, path, err := r.open()
	if err != nil {
		if err.Error() != r.openErr {
			if errors.Is(err, evdev.ErrGrabbed) {
				slog.Error("another process holds the power button; picontrol leaves it alone, "+
					"because systemd-logind would act on the same presses", "err", err, "retry_every", r.b.RetryInterval)
			} else {
				slog.Warn("opening the power button failed; retrying", "device", r.cfg.Device, "err", err, "every", r.b.RetryInterval)
			}
			r.openErr = err.Error()
		}
		r.retryAt = now.Add(r.b.RetryInterval)
		return
	}
	r.openErr = ""
	r.g.Reset()
	r.dev = &openDevice{
		dev:    dev,
		events: make(chan evdev.Event),
		errs:   make(chan error),
		done:   make(chan struct{}),
	}
	go r.dev.read()
	slog.Info("power button opened", "device", r.cfg.Device, "path", path)
}

func (r *buttonRunner) open() (InputDevice, string, error) {
	path, err := r.b.Find(r.cfg.Device)
	if err != nil {
		return nil, "", err
	}
	dev, err := r.b.Open(path)
	return dev, path, err
}

// read passes events to Run until the device fails or is closed.
func (d *openDevice) read() {
	for {
		e, err := d.dev.Read()
		if err != nil {
			select {
			case d.errs <- err:
			case <-d.done:
			}
			return
		}
		select {
		case d.events <- e:
		case <-d.done:
			return
		}
	}
}

func (r *buttonRunner) event(e evdev.Event, now time.Time) {
	switch {
	case e.Type == evdev.EvSyn && e.Code == evdev.SynDropped:
		slog.Warn("power button events were lost")
		r.g.Reset()
	case e.Type == evdev.EvKey && e.Code == evdev.KeyPower && e.Value == evdev.Pressed:
		r.g.Press(now)
	case e.Type == evdev.EvKey && e.Code == evdev.KeyPower && e.Value == evdev.Released:
		for _, g := range r.g.Release(now) {
			r.act(g)
		}
	}
}

// act runs the action configured for gesture.
func (r *buttonRunner) act(gesture string) {
	action := r.cfg.Actions[gesture]
	if action == "" || action == "none" {
		return
	}
	slog.Info("power button", "gesture", gesture, "action", action)
	switch action {
	case "oled_next":
		r.b.OLED.Next()
	case "oled_prev":
		r.b.OLED.Prev()
	case "show_shutdown_screen":
		r.b.OLED.ShowShutdown()
	case "shutdown":
		r.b.power("poweroff")
	case "reboot":
		r.b.power("reboot")
	default:
		slog.Warn("unknown power button action", "action", action)
	}
}

// power runs Power in the background, one call at a time. It isn't tied
// to Run's context: systemd stops picontrol while the shutdown goes on.
func (b *Button) power(action string) {
	if !b.powering.CompareAndSwap(false, true) {
		slog.Info("a power action is already running", "action", action)
		return
	}
	go func() {
		defer b.powering.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), b.PowerTimeout)
		defer cancel()
		if err := b.Power(ctx, action); err != nil {
			attrs := []any{"action", action, "err", err}
			if os.Geteuid() != 0 {
				attrs = append(attrs, "hint", "picontrol isn't root; it needs the polkit rule for logind's power-off and reboot (D7)")
			}
			slog.Error("power action failed", attrs...)
			b.OLED.Wake() // take down the power off screen
		}
	}()
}

// wait returns the time until something is due: a gesture, or a retry.
func (r *buttonRunner) wait(now time.Time) time.Duration {
	d := time.Hour
	if t, ok := r.g.Deadline(); ok {
		d = min(d, t.Sub(now))
	}
	if r.cfg.Enable && r.dev == nil {
		d = min(d, r.retryAt.Sub(now))
	}
	return max(d, time.Millisecond)
}

// close releases the device and its grab, and forgets any half-done gesture.
func (r *buttonRunner) close() {
	if r.dev == nil {
		return
	}
	close(r.dev.done)
	if err := r.dev.dev.Close(); err != nil {
		slog.Warn("closing the power button failed", "err", err)
	}
	r.dev = nil
	r.g.Reset()
}
