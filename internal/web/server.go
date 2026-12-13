// Package web serves picontrol's HTTP API, its WebSocket and the UI.
package web

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/control"
	"github.com/stefankn/picontrol/internal/oled"
	"github.com/stefankn/picontrol/internal/update"
)

// Info describes this picontrol and the values the config allows, so the UI
// doesn't need its own copy of them.
type Info struct {
	Version string `json:"version"`
	// HAT is the HAT's part number, such as "0306V10", or "" if unknown.
	HAT string `json:"hat"`
	// FanLED and VibrationSwitch are what the HAT revision has; the config
	// can override them.
	FanLED          bool `json:"fan_led"`
	VibrationSwitch bool `json:"vibration_switch"`
	// FanHystC is the kernel's hysteresis of each fan step's trip point, in
	// step order: the fan steps down again that far below it. It is fixed
	// at boot. Empty if the trips can't be read or there aren't four.
	FanHystC []float64 `json:"fan_hyst_c"`
	Allowed  Allowed   `json:"allowed"`
	// Docker is picontrol's access to the Docker Engine, as
	// stats.DockerAbsent and the others; it is filled in for each request.
	Docker string `json:"docker"`
}

// Allowed lists the values the config accepts for its enumerated keys.
type Allowed struct {
	TemperatureUnits []string `json:"temperature_units"`
	LEDStyles        []string `json:"led_styles"`
	OLEDRotations    []int    `json:"oled_rotations"`
	OLEDPages        []string `json:"oled_pages"`
	// The values for the elements of custom pages.
	OLEDElementTypes  []string `json:"oled_element_types"`
	OLEDIcons         []string `json:"oled_icons"`
	OLEDPlaceholders  []string `json:"oled_placeholders"`
	OLEDTextAligns    []string `json:"oled_text_aligns"`
	OLEDTextOverflows []string `json:"oled_text_overflows"`
	OLEDBarValues     []string `json:"oled_bar_values"`
	ButtonGestures    []string `json:"button_gestures"`
	ButtonActions     []string `json:"button_actions"`
}

// AllowedValues returns the lists from the config package.
func AllowedValues() Allowed {
	return Allowed{
		TemperatureUnits: config.TemperatureUnits,
		LEDStyles:        config.LEDStyles,
		OLEDRotations:    config.OLEDRotations,
		OLEDPages:        config.OLEDPages,
		// Without "", which the config takes for the default.
		OLEDElementTypes:  config.OLEDElementTypes,
		OLEDIcons:         config.OLEDIcons,
		OLEDPlaceholders:  config.OLEDPlaceholders,
		OLEDTextAligns:    slices.DeleteFunc(slices.Clone(config.OLEDTextAligns), func(s string) bool { return s == "" }),
		OLEDTextOverflows: slices.DeleteFunc(slices.Clone(config.OLEDTextOverflows), func(s string) bool { return s == "" }),
		OLEDBarValues:     config.OLEDBarValues,
		ButtonGestures:    config.ButtonGestures,
		ButtonActions:     config.ButtonActions,
	}
}

// Power shuts down or reboots the Pi, such as *control.Power.
type Power interface {
	Do(action string) error
}

// Server is picontrol's web server.
type Server struct {
	Store  *config.Store
	Status StatusSource
	Power  Power
	// Restart stops picontrol so that systemd starts it again.
	Restart func()
	Info    Info
	// Update reports the last lookup of the latest release; nil answers
	// that nothing has been checked.
	Update func() update.State
	// CheckUpdate looks up the latest release now, such as
	// (*update.Checker).Check; nil answers that checking is off.
	CheckUpdate func(context.Context) (update.State, error)
	// Vars are the OLED's variables, for /api/oled/vars; nil answers 404.
	Vars *oled.Vars
	// Wake wakes the OLED, such as (*control.OLED).Wake; nil does nothing.
	Wake func()
	// Processes lists the processes for /api/processes; nil answers 404.
	Processes ProcessLister
	// Ports lists the listening ports for /api/ports; nil answers 404.
	Ports PortLister
	// Connections lists the TCP connections for /api/connections; nil
	// answers 404.
	Connections ConnectionLister
	// Docker tells picontrol's access to the Docker Engine and the
	// containers' names; nil is as without Docker.
	Docker DockerInfo
	// Containers lists the containers for /api/containers; nil lists none.
	Containers ContainerLister
	// Network reads the interfaces for /api/network; nil answers 404.
	Network NetworkReader
	// Hostname is the Pi's hostname, for the Host check (see guard).
	Hostname string
	// UI is the built web UI; nil serves a placeholder page.
	UI fs.FS

	// Interval is how often the status is sampled; RetryInterval how often
	// a failed listen is tried again.
	Interval      time.Duration
	RetryInterval time.Duration

	hub *hub
}

//go:embed placeholder.html
var placeholder []byte

// Handler returns the server's routes, behind the guard. It is
// exported for tests; Run uses it.
func (s *Server) Handler() http.Handler {
	if s.hub == nil {
		s.hub = newHub(s.Status.collect, s.Store, s.interval())
	}
	mux := http.NewServeMux()
	for _, rt := range s.apiRoutes() {
		mux.HandleFunc(rt.pattern, rt.handler)
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such API route: "+r.Method+" "+r.URL.Path)
	})
	if s.UI != nil {
		// "/" rather than "GET /", which would conflict with "/api/" above.
		files := uiCache(http.FileServerFS(s.UI))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			files.ServeHTTP(w, r)
		})
	} else {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(placeholder)
		})
	}
	return guard(s.Hostname, noStore(mux))
}

// route is one API route: a ServeMux pattern and its handler.
type route struct {
	pattern string
	handler http.HandlerFunc
}

// apiRoutes lists the API's routes. openapi.yaml describes each of them;
// a test checks that the two list the same routes.
func (s *Server) apiRoutes() []route {
	return []route{
		{"GET /api/info", func(w http.ResponseWriter, r *http.Request) {
			info := s.Info
			if info.FanHystC == nil {
				info.FanHystC = []float64{}
			}
			info.Docker = s.dockerAccess()
			writeJSON(w, http.StatusOK, info)
		}},
		{"GET /api/update", func(w http.ResponseWriter, r *http.Request) {
			st := update.State{Current: s.Info.Version}
			if s.Update != nil {
				st = s.Update()
			}
			writeJSON(w, http.StatusOK, st)
		}},
		{"POST /api/update/check", s.checkUpdate},
		{"GET /api/config", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, s.Store.Get())
		}},
		{"PATCH /api/config", s.patchConfig},
		{"GET /api/status", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, s.hub.status())
		}},
		{"GET /api/history", s.history},
		{"GET /api/processes", s.processes},
		{"GET /api/containers", s.containers},
		{"GET /api/ports", s.ports},
		{"GET /api/network", s.network},
		{"GET /api/connections", s.connections},
		{"GET /api/oled/vars", s.getVars},
		{"PATCH /api/oled/vars", s.patchVars},
		{"POST /api/oled/render", s.renderOLED},
		{"POST /api/system/{action}", s.system},
		{"GET /api/ws", s.hub.serveWS},
		{"GET /api/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/yaml")
			w.Write(specWithVersion(s.Info.Version))
		}},
	}
}

//go:embed openapi.yaml
var spec []byte

// specVersion is the version line in openapi.yaml that specWithVersion
// replaces.
const specVersion = "\n  version: dev\n"

// specWithVersion returns openapi.yaml with info.version set to version.
func specWithVersion(version string) []byte {
	if version == "" {
		return spec
	}
	// A JSON string is a valid YAML scalar.
	return bytes.Replace(spec, []byte(specVersion), []byte("\n  version: "+strconv.Quote(version)+"\n"), 1)
}

func (s *Server) interval() time.Duration {
	if s.Interval > 0 {
		return s.Interval
	}
	return time.Second
}

// maxPatch is the largest config patch accepted. The config is about
// 1 KiB without custom pages; 16 custom pages of 32 elements are about 100 KiB.
const maxPatch = 256 << 10

func (s *Server) patchConfig(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPatch))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "the patch is too large")
		return
	}
	cfg, err := s.Store.Patch(body)
	var verrs config.ValidationErrors
	switch {
	case errors.As(err, &verrs):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid config", "errors": verrs})
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Info("config changed through the API", "patch", string(body))
		writeJSON(w, http.StatusOK, cfg)
	}
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	if s.CheckUpdate == nil {
		writeError(w, http.StatusConflict, update.ErrCheckOff.Error())
		return
	}
	st, err := s.CheckUpdate(r.Context())
	switch {
	case errors.Is(err, update.ErrCheckOff):
		writeError(w, http.StatusConflict, err.Error())
	case r.Context().Err() != nil:
		// The client is gone.
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusOK, st)
	}
}

func (s *Server) system(w http.ResponseWriter, r *http.Request) {
	switch action := r.PathValue("action"); action {
	case "poweroff", "reboot":
		err := s.Power.Do(action)
		switch {
		case errors.Is(err, control.ErrPowerBusy):
			writeError(w, http.StatusConflict, err.Error())
		case err != nil:
			writeError(w, http.StatusInternalServerError, err.Error())
		default:
			slog.Info("power action requested through the API", "action", action)
			writeJSON(w, http.StatusAccepted, map[string]string{"status": action + " started"})
		}
	case "restart":
		slog.Info("restart requested through the API")
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "restarting"})
		go s.Restart()
	default:
		writeError(w, http.StatusNotFound, "unknown system action "+action+"; use poweroff, reboot or restart")
	}
}

// Run serves until ctx is done. If the address can't be listened on, it
// logs that and tries again every RetryInterval, so the drivers keep
// running. server.listen is read once: a change applies at the next start,
// because a wrong address would otherwise lock the UI out at once.
func (s *Server) Run(ctx context.Context) {
	handler := s.Handler()
	addr := s.Store.Get().Server.Listen
	go s.hub.run(ctx)
	go func() {
		for l := range config.Watch(ctx, s.Store, func(c config.Config) string { return c.Server.Listen }) {
			if l != addr {
				slog.Info("server.listen changed; it takes effect when picontrol next starts", "listening_on", addr, "new", l)
			}
		}
	}()

	ln, ok := s.listen(ctx, addr)
	if !ok {
		return
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()
	slog.Info("web server listening", "addr", ln.Addr().String())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("web server failed", "err", err)
	}
	<-done
}

// listen opens addr, trying again every RetryInterval until it works or
// ctx is done.
func (s *Server) listen(ctx context.Context, addr string) (net.Listener, bool) {
	retry := s.RetryInterval
	if retry <= 0 {
		retry = 10 * time.Second
	}
	var lastErr string
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, true
		}
		if err.Error() != lastErr {
			slog.Warn("web server can't listen; retrying", "addr", addr, "err", err, "every", retry)
			lastErr = err.Error()
		}
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(retry):
		}
	}
}

// noStore keeps browsers from caching API answers.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// uiCache sets how browsers cache the UI. Vite puts a content hash in the
// names of the files under assets/, so they never change; index.html, which
// names them, is checked again on every load, so an update shows at once.
func uiCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
