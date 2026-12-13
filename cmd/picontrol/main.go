// Command picontrol controls the Pironman 5 case's OLED display, RGB LEDs
// and fans.
//
// Usage:
//
//	picontrol [-config path]       run the service
//	picontrol probe [-watch 1s]    print the hardware found, read-only
//	picontrol restore-trips        put back the CPU fan trips saved at boot
//	picontrol grant-trips          let the picontrol group write the trips (root)
//	picontrol update [-check] [-version vX.Y.Z]
//	                               install the latest release from GitHub (root)
//	picontrol version              print the version
//	picontrol help [command]       print the help, or a command's
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/control"
	"github.com/stefankn/picontrol/internal/hw/cpufan"
	"github.com/stefankn/picontrol/internal/hw/hat"
	"github.com/stefankn/picontrol/internal/oled"
	"github.com/stefankn/picontrol/internal/stats"
	"github.com/stefankn/picontrol/internal/update"
	"github.com/stefankn/picontrol/internal/web"
	webui "github.com/stefankn/picontrol/web"
)

func main() {
	// The service's flags are defined first, so that the help command lists
	// them too.
	configPath := flag.String("config", "/etc/picontrol/config.json", "path to the config file")
	stateDir := flag.String("state-dir", defaultStateDir, "directory for state kept across restarts")
	flag.Usage = mainUsage

	if len(os.Args) > 1 {
		if c, ok := lookupCommand(os.Args[1]); ok {
			if err := c.run(os.Args[2:]); err != nil {
				fmt.Fprintf(os.Stderr, "picontrol %s: %v\n", c.name, err)
				os.Exit(1)
			}
			return
		}
	}

	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "picontrol: unknown command %q\n\n", flag.Arg(0))
		flag.Usage()
		os.Exit(2)
	}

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

	err := run(*configPath, *stateDir)
	switch {
	case errors.Is(err, errRestart):
		slog.Info("exiting for a restart; under systemd, picontrol starts again", "exit_status", restartExitStatus)
		os.Exit(restartExitStatus)
	case err != nil:
		fmt.Fprintln(os.Stderr, "picontrol:", err)
		os.Exit(1)
	}
}

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func printVersion(args []string) error {
	fs := newFlagSet("version")
	fs.Parse(args)
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	fmt.Println(version)
	return nil
}

// errRestart is returned by run when a restart was asked for through the
// API. picontrol then exits with restartExitStatus, which the systemd
// unit's Restart= setting turns into a new start.
var errRestart = errors.New("restart requested")

const restartExitStatus = 3

// defaultStateDir is where picontrol keeps state, such as the CPU fan trips
// the kernel had at boot. The systemd unit's StateDirectory creates it.
const defaultStateDir = "/var/lib/picontrol"

func run(configPath, stateDir string) error {
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, restart := context.WithCancelCause(sigCtx)
	defer restart(nil)

	store, err := config.Load(configPath)
	if err != nil {
		return err
	}
	cfg := store.Get()
	slog.Info("config loaded",
		"version", version,
		"path", store.Path(),
		"listen", cfg.Server.Listen,
		"leds", cfg.LEDs.Enable,
		"oled", cfg.OLED.Enable,
		"button", cfg.Button.Enable,
		"case_fan_mode", cfg.Fan.CaseFanMode,
		"trips_c", cfg.Fan.TripsC,
	)
	h, fan := logHardware(cfg)
	step := func() (int, error) { return 0, errors.New("no thermal zone") }
	if fan != nil {
		startFanCurve(ctx, store, fan, stateDir)
		step = fan.Step
	}

	// Drivers that must clean up before picontrol exits run in wg.
	var wg sync.WaitGroup
	caseFans := control.NewCaseFans(step, h.HasFanLED())
	wg.Go(func() { caseFans.Run(ctx, store) })
	wg.Go(func() { control.NewLEDs().Run(ctx, store) })
	// Docker is asked only with the user's consent: picontrol in the
	// docker group (README, "Docker containers").
	docker := stats.NewDocker(stats.DockerSocket)
	slog.Info("docker", "access", docker.Access())
	sampler := control.NewSampler("/", fan)
	sampler.Docker = docker
	display := control.NewOLED(sampler.Sample)
	// Variables that scripts set through the API, for custom pages.
	display.Vars = oled.NewVars()
	wg.Go(func() { display.Run(ctx, store) })
	// The button's actions page the OLED and power off. Closing the device
	// releases its grab, which hands the button back to systemd-logind.
	power := control.NewPower(display)
	wg.Go(func() { control.NewButton(display, power).Run(ctx, store) })

	// Looks up the latest release while updates.check is on.
	checker := &update.Checker{Client: &update.Client{UserAgent: "picontrol/" + version}, Current: version}
	go checker.Run(ctx, config.Watch(ctx, store, func(c config.Config) bool { return c.Updates.Check }))

	srv := newServer(store, h, fan, caseFans, power, func() { restart(errRestart) })
	srv.Docker, srv.Containers = docker, stats.NewContainers("/", docker).List
	srv.Update = checker.State
	srv.Vars, srv.Wake = display.Vars, display.Wake
	srv.CheckUpdate = checker.Check
	wg.Go(func() { srv.Run(ctx) })

	<-ctx.Done()
	slog.Info("shutting down")
	wg.Wait()
	if errors.Is(context.Cause(ctx), errRestart) {
		return errRestart
	}
	return nil
}

// newServer builds the web server. Its status has its own Sampler, so its
// CPU use is measured between its own samples, not the OLED's.
func newServer(store *config.Store, h hat.Info, fan *cpufan.Fan, caseFans *control.CaseFans, power *control.Power, restart func()) *web.Server {
	src := web.StatusSource{
		Sample:   control.NewSampler("/", fan).Sample,
		CaseFans: caseFans.On,
	}
	if fan != nil && fan.HasFan() {
		src.FanStep, src.FanMaxStep = fan.Step, fan.MaxStep
	}
	hostname, err := os.Hostname()
	if err != nil {
		slog.Warn("reading the hostname failed; the web UI only answers by IP address and localhost", "err", err)
	}
	return &web.Server{
		Store:   store,
		Status:  src,
		Power:   power,
		Restart: restart,
		Info: web.Info{
			Version:         version,
			HAT:             h.PartNumber,
			FanLED:          h.HasFanLED(),
			VibrationSwitch: h.HasVibrationSwitch(),
			FanHystC:        fanHysteresis(fan),
			Allowed:         web.AllowedValues(),
		},
		Processes:   stats.NewProcesses("/").List,
		Ports:       stats.NewPorts("/").List,
		Connections: stats.NewConnections("/").List,
		Network:     func() (stats.Network, error) { return stats.ReadNetwork("/", stats.InterfaceAddrs) },
		Hostname:    hostname,
		UI:          webui.FS(),
	}
}

// fanHysteresis returns the hysteresis of the fan curve's trip points, for
// the UI's curve, or nil if there is no curve of CurveSteps trips.
func fanHysteresis(fan *cpufan.Fan) []float64 {
	if fan == nil {
		return nil
	}
	active, err := fan.ActiveTrips()
	if err != nil || len(active) != cpufan.CurveSteps {
		return nil
	}
	out := make([]float64, len(active))
	for i, t := range active {
		out[i] = t.HystC
	}
	return out
}

// logHardware logs what was found, once, at startup. It returns the HAT
// and the CPU fan, which is nil if there is no thermal zone.
func logHardware(cfg config.Config) (hat.Info, *cpufan.Fan) {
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
		"fan_led", control.Override(cfg.Hardware.FanLED, h.HasFanLED()),
		"vibration_switch", control.Override(cfg.Hardware.VibrationSwitch, h.HasVibrationSwitch()),
	)

	fan, err := cpufan.Open("/")
	if err != nil {
		slog.Warn("no thermal zone; CPU fan control unavailable, case fans always on", "err", err)
		return h, nil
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
		slog.Warn("no pwm-fan cooling device; the trips are still set, but there is no fan to read, so the case fans stay on")
		return h, fan
	}
	maxStep, err := fan.MaxStep()
	if err != nil {
		slog.Warn("reading max_state failed", "err", err)
	}
	slog.Info("CPU fan", "cooling_device", fan.CoolingDevice(), "max_state", maxStep)
	return h, fan
}

// startFanCurve writes the config's fan curve to the kernel's trip points
// now and after every change to it. The kernel does the control, so
// nothing needs undoing when picontrol stops. Failures are logged; the
// kernel then keeps the curve it had.
func startFanCurve(ctx context.Context, store *config.Store, fan *cpufan.Fan, stateDir string) {
	active, err := fan.ActiveTrips()
	if err != nil {
		slog.Warn("reading trip points failed; fan curve control off", "err", err)
		return
	}
	if len(active) != cpufan.CurveSteps {
		slog.Warn("fan curve control off", "err", cpufan.ErrCurveShape, "active_trips", len(active))
		return
	}
	if err := fan.SaveOriginal("/", filepath.Join(stateDir, cpufan.OriginalFile)); err != nil {
		// Without the originals, uninstalling can't put them back before
		// a reboot. That is no reason to leave the user's curve unset.
		slog.Warn("saving the kernel's trip points failed", "err", err)
	}

	curves := config.Watch(ctx, store, func(c config.Config) [cpufan.CurveSteps]float64 { return c.Fan.TripsC })
	go func() {
		for curve := range curves {
			err := fan.SetCurve(curve)
			switch {
			case errors.Is(err, fs.ErrPermission):
				slog.Warn("writing the fan curve needs write access to the trip points (run as root, or as the installed service)", "err", err)
			case err != nil:
				slog.Warn("writing the fan curve failed", "err", err)
			default:
				slog.Info("fan curve set", "zone", fan.Zone(), "trips_c", curve)
			}
		}
	}()
}
