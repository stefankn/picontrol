// Package control holds the logic that drives the hardware from the config
// and the sensors: which state each output should be in, and when.
package control

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/gpio"
)

// CaseFansConfig is the part of the config the case fans use.
type CaseFansConfig struct {
	// Mode is the lowest CPU fan step at which the case fans run; 0 means
	// always.
	Mode      int
	ChipLabel string
	Pin       int
	// LED is whether there is a fan LED to drive; it follows the fans.
	LED    bool
	LEDPin int
}

// hardware returns the settings that need the lines opened again when
// they change, which is everything but the mode.
func (c CaseFansConfig) hardware() CaseFansConfig {
	c.Mode = 0
	return c
}

// Opener requests the case fan line and, when cfg.LED is set, the fan LED
// line, both driven high from the start. led is nil without a fan LED.
type Opener func(cfg CaseFansConfig) (fan, led gpio.Line, err error)

// CaseFans switches the case fans on when the CPU fan's step reaches the
// configured mode (D5). The kernel sets the step from the fan curve.
//
// The fans fail on: they start on, stay on while the step can't be read,
// and are switched on when Run returns.
type CaseFans struct {
	// Step reads the CPU fan's current step, such as cpufan.Fan.Step.
	Step func() (int, error)
	// HasFanLED is the HAT's answer, used when hardware.fan_led is unset.
	HasFanLED bool
	Open      Opener
	// Interval is how often the step is read; RetryInterval how often a
	// line that couldn't be opened is tried again.
	Interval      time.Duration
	RetryInterval time.Duration

	state atomic.Int32 // stateUnknown, stateOff or stateOn
}

const (
	stateUnknown int32 = iota
	stateOff
	stateOn
)

// NewCaseFans returns CaseFans with the real GPIO lines and pm_auto's
// timing: a read every second.
func NewCaseFans(step func() (int, error), hasFanLED bool) *CaseFans {
	return &CaseFans{
		Step:          step,
		HasFanLED:     hasFanLED,
		Open:          OpenLines,
		Interval:      time.Second,
		RetryInterval: 10 * time.Second,
	}
}

// OpenLines is the Opener for the real hardware.
func OpenLines(cfg CaseFansConfig) (fan, led gpio.Line, err error) {
	fan, err = gpio.OpenOutput(cfg.ChipLabel, cfg.Pin, "picontrol-case-fans", true)
	if err != nil {
		return nil, nil, err
	}
	if cfg.LED {
		led, err = gpio.OpenOutput(cfg.ChipLabel, cfg.LEDPin, "picontrol-fan-led", true)
		if err != nil {
			fan.Close()
			return nil, nil, err
		}
	}
	return fan, led, nil
}

// On reports whether the case fans are on. known is false until the lines
// are open and the first state is written.
func (c *CaseFans) On() (on, known bool) {
	s := c.state.Load()
	return s == stateOn, s != stateUnknown
}

// Run drives the case fans until ctx is done, following the config in
// store. When it returns, the fans are on and the lines are released.
func (c *CaseFans) Run(ctx context.Context, store *config.Store) {
	cfgs := config.Watch(ctx, store, func(cc config.Config) CaseFansConfig {
		return CaseFansConfig{
			Mode:      cc.Fan.CaseFanMode,
			ChipLabel: cc.Hardware.GPIOChipLabel,
			Pin:       cc.Fan.CaseFanPin,
			LED:       Override(cc.Hardware.FanLED, c.HasFanLED),
			LEDPin:    cc.Hardware.FanLEDPin,
		}
	})
	r := runner{c: c, cfg: <-cfgs}
	defer r.release()

	tick := time.NewTicker(c.Interval)
	defer tick.Stop()
	for {
		r.openIfDue()
		r.update()
		select {
		case <-ctx.Done():
			return
		case cfg, ok := <-cfgs:
			if !ok {
				return
			}
			if cfg.hardware() != r.cfg.hardware() {
				slog.Info("case fan pins changed; opening the lines again")
				r.release()
			}
			r.cfg = cfg
		case <-tick.C:
		}
	}
}

// runner is the state of one Run.
type runner struct {
	c        *CaseFans
	cfg      CaseFansConfig
	fan, led gpio.Line

	retryAt time.Time
	openErr string // last open error logged, so a retry doesn't repeat it
	stepErr bool   // whether the step read failure was logged
}

func (r *runner) openIfDue() {
	if r.fan != nil || time.Now().Before(r.retryAt) {
		return
	}
	fan, led, err := r.c.Open(r.cfg)
	if err != nil {
		if err.Error() != r.openErr {
			slog.Warn("opening the case fan line failed; retrying", "err", err, "every", r.c.RetryInterval)
			r.openErr = err.Error()
		}
		r.retryAt = time.Now().Add(r.c.RetryInterval)
		return
	}
	r.fan, r.led, r.openErr = fan, led, ""
	// Opened high.
	r.c.state.Store(stateOn)
	slog.Info("case fan line opened", "chip", r.cfg.ChipLabel, "pin", r.cfg.Pin, "fan_led", r.cfg.LED)
}

func (r *runner) update() {
	if r.fan == nil {
		return
	}
	step, err := r.c.Step()
	switch {
	case err != nil && !r.stepErr:
		slog.Warn("reading the CPU fan step failed; case fans on", "err", err)
		r.stepErr = true
	case err == nil && r.stepErr:
		slog.Info("reading the CPU fan step works again")
		r.stepErr = false
	}
	on := r.cfg.Mode == 0 || err != nil || step >= r.cfg.Mode

	want := stateOff
	if on {
		want = stateOn
	}
	if r.c.state.Load() == want {
		return
	}
	if err := r.set(on); err != nil {
		slog.Warn("switching the case fans failed", "on", on, "err", err)
		r.c.state.Store(stateUnknown) // try again on the next tick
		return
	}
	r.c.state.Store(want)
	slog.Info("case fans "+map[bool]string{true: "on", false: "off"}[on], "step", step, "mode", r.cfg.Mode)
}

func (r *runner) set(on bool) error {
	err := r.fan.Set(on)
	if r.led != nil {
		err = errors.Join(err, r.led.Set(on))
	}
	return err
}

// release switches the fans on, fail-safe, and lets the lines go.
func (r *runner) release() {
	if r.fan == nil {
		return
	}
	if err := r.set(true); err != nil {
		slog.Warn("switching the case fans on before release failed", "err", err)
	}
	r.fan.Close()
	if r.led != nil {
		r.led.Close()
	}
	r.fan, r.led = nil, nil
	r.retryAt = time.Time{}
	r.c.state.Store(stateUnknown)
}

// Override returns the config's value when it is set, else the detected one.
func Override(cfg *bool, detected bool) bool {
	if cfg != nil {
		return *cfg
	}
	return detected
}
