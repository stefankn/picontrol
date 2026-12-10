// Command picontrol controls the Pironman 5 case's OLED display, RGB LEDs
// and fans.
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
)

func main() {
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

	// Drivers and the web server are started here in later steps.

	<-ctx.Done()
	slog.Info("shutting down")
	return nil
}
