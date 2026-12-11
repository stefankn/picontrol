package control

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

// ErrPowerBusy means a shutdown or reboot is already under way.
var ErrPowerBusy = errors.New("a shutdown or reboot is already under way")

// Power shuts the Pi down or reboots it, for the power button and the API.
// It shows the power off screen first, and runs one action at a time.
type Power struct {
	// Exec runs "poweroff" or "reboot", such as SystemPower.
	Exec func(ctx context.Context, action string) error
	OLED ButtonOLED
	// Timeout is how long Exec may take.
	Timeout time.Duration

	busy atomic.Bool
}

// NewPower returns a Power that runs systemctl.
func NewPower(display ButtonOLED) *Power {
	return &Power{Exec: SystemPower, OLED: display, Timeout: 30 * time.Second}
}

// Do starts action, "poweroff" or "reboot", in the background and returns
// at once; a failure is logged and takes the power off screen down. It
// isn't tied to any caller's context: systemd stops picontrol while the
// shutdown goes on.
func (p *Power) Do(action string) error {
	if action != "poweroff" && action != "reboot" {
		return fmt.Errorf("unknown power action %q", action)
	}
	if !p.busy.CompareAndSwap(false, true) {
		return ErrPowerBusy
	}
	p.OLED.ShowShutdown()
	slog.Info("power action", "action", action)
	go func() {
		defer p.busy.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), p.Timeout)
		defer cancel()
		if err := p.Exec(ctx, action); err != nil {
			attrs := []any{"action", action, "err", err}
			if os.Geteuid() != 0 {
				attrs = append(attrs, "hint", "picontrol isn't root; it needs the polkit rule for logind's power-off and reboot (D7)")
			}
			slog.Error("power action failed", attrs...)
			p.OLED.Wake() // take down the power off screen
		}
	}()
	return nil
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
