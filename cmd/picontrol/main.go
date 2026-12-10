// Command picontrol controls the Pironman 5 case's OLED display, RGB LEDs
// and fans.
//
// Usage:
//
//	picontrol [-config path]       run the service
//	picontrol probe [-watch 1s]    print the hardware found, read-only
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/cpufan"
	"github.com/stefankn/picontrol/internal/hw/hat"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		if err := probe(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "picontrol probe:", err)
			os.Exit(1)
		}
		return
	}

	configPath := flag.String("config", "/etc/picontrol/config.json", "path to the config file")
	flag.Parse()

	// journald adds its own timestamps.
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	slog.SetDefault(log)

	if err := run(*configPath); err != nil {
		fmt.Fprintln(os.Stderr, "picontrol:", err)
		os.Exit(1)
	}
}

func run(configPath string) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store, err := config.Load(configPath)
	if err != nil {
		return err
	}
	cfg := store.Get()
	slog.Info("config loaded",
		"path", store.Path(),
		"listen", cfg.Server.Listen,
		"leds", cfg.LEDs.Enable,
		"oled", cfg.OLED.Enable,
		"button", cfg.Button.Enable,
		"case_fan_mode", cfg.Fan.CaseFanMode,
		"trips_c", cfg.Fan.TripsC,
	)
	logHardware(cfg)

	// Drivers and the web server are started here in later steps.

	<-ctx.Done()
	slog.Info("shutting down")
	return nil
}

// logHardware logs what was found, once, at startup.
func logHardware(cfg config.Config) {
	h, err := hat.Detect("/")
	if err != nil {
		slog.Warn("reading the HAT failed; assuming 0306V10", "err", err)
	}
	part := h.PartNumber
	if !h.Found {
		part = "not found, assuming 0306V10"
	}
	slog.Info("HAT",
		"part_number", part,
		"fan_led", override(cfg.Hardware.FanLED, h.HasFanLED()),
		"vibration_switch", override(cfg.Hardware.VibrationSwitch, h.HasVibrationSwitch()),
	)

	fan, err := cpufan.Open("/")
	if err != nil {
		slog.Warn("no thermal zone; CPU fan control unavailable", "err", err)
		return
	}
	if fan.FellBack {
		slog.Warn("no thermal zone of type cpu-thermal; using " + fan.Zone())
	}
	trips, err := fan.Trips()
	if err != nil {
		slog.Warn("reading trip points failed", "err", err)
	}
	for _, t := range trips {
		slog.Info("trip point", "zone", fan.Zone(), "index", t.Index, "type", t.Type, "temp_c", t.TempC, "hyst_c", t.HystC)
	}
	if !fan.HasFan() {
		slog.Warn("no pwm-fan cooling device; running without CPU fan control")
		return
	}
	maxStep, err := fan.MaxStep()
	if err != nil {
		slog.Warn("reading max_state failed", "err", err)
	}
	slog.Info("CPU fan", "cooling_device", fan.CoolingDevice(), "max_state", maxStep)
}

// override returns the config's value when it is set, else the detected one.
func override(cfg *bool, detected bool) bool {
	if cfg != nil {
		return *cfg
	}
	return detected
}
