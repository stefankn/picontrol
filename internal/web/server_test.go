package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/control"
	"github.com/stefankn/picontrol/internal/oled"
	"github.com/stefankn/picontrol/internal/stats"
	"github.com/stefankn/picontrol/internal/update"
)

type fakePower struct {
	mu      sync.Mutex
	actions []string
	err     error
}

func (p *fakePower) Do(action string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.actions = append(p.actions, action)
	return nil
}

type rig struct {
	t        *testing.T
	store    *config.Store
	power    *fakePower
	restarts chan struct{}
	srv      *Server
	ts       *httptest.Server
}

func newRig(t *testing.T) *rig {
	t.Helper()
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, store: store, power: &fakePower{}, restarts: make(chan struct{}, 1)}
	r.srv = &Server{
		Store: store,
		Status: StatusSource{
			Sample: func() oled.Snapshot {
				s := oled.Unknown()
				s.TempC, s.CPUPercent = 45.5, 12
				s.IPs = []stats.IP{{Interface: "eth0", Addr: "192.168.1.2"}}
				return s
			},
			FanStep:  func() (int, error) { return 1, nil },
			CaseFans: func() (bool, bool) { return true, true },
			Traffic: func(time.Time) []stats.Rate {
				return []stats.Rate{
					{Interface: "eth0", Kind: stats.KindEthernet, Physical: true, RxBps: 1234.4, TxBps: 56.6},
					{Interface: "wg0", Kind: stats.KindVPN, RxBps: math.NaN(), TxBps: math.NaN()},
				}
			},
		},
		Power:    r.power,
		Restart:  func() { r.restarts <- struct{}{} },
		Info:     Info{Version: "test", HAT: "0306V10", Allowed: AllowedValues()},
		Hostname: "pi",
		Interval: 10 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.ts = httptest.NewUnstartedServer(r.srv.Handler())
	r.ts.Config.BaseContext = func(net.Listener) context.Context { return ctx }
	t.Cleanup(func() { cancel(); r.ts.Close() })
	go r.srv.hub.run(ctx)
	r.ts.Start()
	return r
}

// do sends a request; headers alternate name, value. The answer is checked
// against openapi.yaml.
func (r *rig) do(method, path, body string, headers ...string) (int, string) {
	r.t.Helper()
	req, err := http.NewRequest(method, r.ts.URL+path, strings.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	if body != "" || method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	checkResponse(r.t, req, resp, data)
	return resp.StatusCode, string(data)
}

func TestGuard(t *testing.T) {
	r := newRig(t)
	patch := `{"leds": {"speed": 10}}`
	for _, tc := range []struct {
		name         string
		method, path string
		body         string
		headers      []string
		want         int
	}{
		{"GET by IP", "GET", "/api/config", "", nil, 200},
		{"GET by hostname", "GET", "/api/config", "", []string{"Host", "pi:8080"}, 200},
		{"GET by mDNS name", "GET", "/api/config", "", []string{"Host", "PI.local:8080"}, 200},
		{"GET by localhost", "GET", "/api/config", "", []string{"Host", "localhost:8080"}, 200},
		{"GET by IPv6", "GET", "/api/config", "", []string{"Host", "[fe80::1]:8080"}, 200},
		{"rebinding host", "GET", "/api/config", "", []string{"Host", "evil.example:8080"}, 421},
		{"rebinding host on the page", "GET", "/", "", []string{"Host", "pi.evil.example"}, 421},
		{"PATCH from curl", "PATCH", "/api/config", patch, nil, 200},
		{"PATCH from own page", "PATCH", "/api/config", patch, []string{"Host", "pi.local:8080", "Origin", "http://pi.local:8080"}, 200},
		{"PATCH from another site", "PATCH", "/api/config", patch, []string{"Origin", "http://evil.example"}, 403},
		{"PATCH from a null origin", "PATCH", "/api/config", patch, []string{"Origin", "null"}, 403},
		{"PATCH as a form", "PATCH", "/api/config", patch, []string{"Content-Type", "application/x-www-form-urlencoded"}, 415},
		{"PATCH as text", "PATCH", "/api/config", patch, []string{"Content-Type", "text/plain"}, 415},
		{"merge patch type", "PATCH", "/api/config", patch, []string{"Content-Type", "application/merge-patch+json"}, 200},
		{"system POST as a form", "POST", "/api/system/reboot", "", []string{"Content-Type", "text/plain"}, 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code, body := r.do(tc.method, tc.path, tc.body, tc.headers...); code != tc.want {
				t.Errorf("status %d, want %d: %s", code, tc.want, body)
			}
		})
	}
	if len(r.power.actions) != 0 {
		t.Errorf("a refused request reached Power: %v", r.power.actions)
	}
}

func TestConfigRoutes(t *testing.T) {
	r := newRig(t)
	code, body := r.do("GET", "/api/config", "")
	var cfg config.Config
	if code != 200 || json.Unmarshal([]byte(body), &cfg) != nil || cfg.LEDs.Color != "#0a1aff" {
		t.Fatalf("GET /api/config: %d %s", code, body)
	}

	code, body = r.do("PATCH", "/api/config", `{"leds": {"color": "#ff0000"}, "temperature_unit": "F"}`)
	if code != 200 || json.Unmarshal([]byte(body), &cfg) != nil || cfg.LEDs.Color != "#ff0000" || cfg.TemperatureUnit != "F" {
		t.Fatalf("PATCH: %d %s", code, body)
	}
	if got := r.store.Get(); got.LEDs.Color != "#ff0000" {
		t.Errorf("store has color %s after PATCH", got.LEDs.Color)
	}

	code, body = r.do("PATCH", "/api/config", `{"leds": {"brightness": 500, "colour": "red"}}`)
	var errResp struct {
		Errors config.ValidationErrors `json:"errors"`
	}
	if code != 400 || json.Unmarshal([]byte(body), &errResp) != nil || len(errResp.Errors) != 1 || errResp.Errors[0].Path != "leds.colour" {
		t.Errorf("unknown key: %d %s", code, body)
	}
	code, body = r.do("PATCH", "/api/config", `{"leds": {"brightness": 500}}`)
	if code != 400 || !strings.Contains(body, `"path":"leds.brightness"`) {
		t.Errorf("invalid value: %d %s", code, body)
	}
	code, body = r.do("PATCH", "/api/config", `{"oled": {"pages": ["custom:home"], "custom_pages": {"home": {"elements": [
		{"type": "text", "x": 64, "y": 0, "size": 14, "align": "center", "text": "{hostname}"},
		{"type": "bar", "x": 0, "y": 52, "w": 128, "h": 8, "value": "disk:sda"}]}}}}`)
	if code != 200 || json.Unmarshal([]byte(body), &cfg) != nil || len(cfg.OLED.CustomPages["home"].Elements) != 2 {
		t.Errorf("custom page: %d %s", code, body)
	}
	code, body = r.do("PATCH", "/api/config", `{"oled": {"pages": ["mix"], "custom_pages": {"home": null}}}`)
	cfg = config.Config{} // Unmarshal would keep the old map's entries
	if code != 200 || json.Unmarshal([]byte(body), &cfg) != nil || len(cfg.OLED.CustomPages) != 0 {
		t.Errorf("custom page deleted: %d %s", code, body)
	}
	if code, body = r.do("PATCH", "/api/config", `not json`); code != 400 || !strings.Contains(body, "JSON object") {
		t.Errorf("broken JSON: %d %s", code, body)
	}
	if code, _ = r.do("PATCH", "/api/config", `{"x": "`+strings.Repeat("a", maxPatch)+`"}`); code != 413 {
		t.Errorf("huge patch: %d, want 413", code)
	}
}

func TestInfoAndStatus(t *testing.T) {
	r := newRig(t)
	code, body := r.do("GET", "/api/info", "")
	if code != 200 || !strings.Contains(body, `"hat":"0306V10"`) || !strings.Contains(body, `"rainbow_reverse"`) {
		t.Errorf("info: %d %s", code, body)
	}
	if !strings.Contains(body, `"fan_hyst_c":[]`) {
		t.Errorf("an unknown hysteresis should be an empty list: %s", body)
	}
	r.srv.Info.FanHystC = []float64{5, 5, 4.5, 5}
	if _, body = r.do("GET", "/api/info", ""); !strings.Contains(body, `"fan_hyst_c":[5,5,4.5,5]`) {
		t.Errorf("info: %s", body)
	}

	code, body = r.do("GET", "/api/status", "")
	var st Status
	if code != 200 || json.Unmarshal([]byte(body), &st) != nil {
		t.Fatalf("status: %d %s", code, body)
	}
	if st.TemperatureC == nil || *st.TemperatureC != 45.5 || st.CPUFan.Step == nil || *st.CPUFan.Step != 1 ||
		st.CaseFans.On == nil || !*st.CaseFans.On || st.Memory != nil || st.CPUFan.RPM != nil || len(st.IPs) != 1 {
		t.Errorf("status = %s", body)
	}
	if !strings.Contains(body, `"memory":null`) || !strings.Contains(body, `"disks":[]`) {
		t.Errorf("missing values should be null, lists empty: %s", body)
	}
}

func TestUpdate(t *testing.T) {
	r := newRig(t)
	// Without a checker: nothing checked, the running version.
	code, body := r.do("GET", "/api/update", "")
	if code != 200 || body != `{"current":"test","checked":false,"available":false}`+"\n" {
		t.Errorf("update without a checker: %d %s", code, body)
	}

	r.srv.Update = func() update.State {
		return update.State{Current: "v0.4.0", Checked: true, Latest: "v0.5.0", URL: "https://example.test/v0.5.0", Available: true}
	}
	code, body = r.do("GET", "/api/update", "")
	if code != 200 || !strings.Contains(body, `"latest":"v0.5.0"`) || !strings.Contains(body, `"available":true`) {
		t.Errorf("update: %d %s", code, body)
	}
}

func TestCheckUpdate(t *testing.T) {
	r := newRig(t)
	// Without a checker: off.
	if code, body := r.do("POST", "/api/update/check", ""); code != 409 {
		t.Errorf("check without a checker: %d %s, want 409", code, body)
	}

	var err error
	r.srv.CheckUpdate = func(context.Context) (update.State, error) {
		return update.State{Current: "v0.4.0", Checked: true, Latest: "v0.5.0", URL: "https://example.test/v0.5.0", Available: true}, err
	}
	if code, body := r.do("POST", "/api/update/check", ""); code != 200 || !strings.Contains(body, `"latest":"v0.5.0"`) {
		t.Errorf("check: %d %s", code, body)
	}
	err = update.ErrCheckOff
	if code, body := r.do("POST", "/api/update/check", ""); code != 409 {
		t.Errorf("check while off: %d %s, want 409", code, body)
	}
	err = errors.New("looking up the latest release: 403 rate limited")
	if code, body := r.do("POST", "/api/update/check", ""); code != 502 || !strings.Contains(body, "rate limited") {
		t.Errorf("failed check: %d %s, want 502", code, body)
	}
	if code, _ := r.do("GET", "/api/update/check", ""); code != 404 {
		t.Errorf("GET of the check route: %d, want 404", code)
	}
}

func TestCollectWithoutSources(t *testing.T) {
	st := StatusSource{Sample: oled.Unknown}.Collect()
	if st.TemperatureC != nil || st.CPUPercent != nil || st.CPUFan.Present || st.CaseFans.On != nil || st.Network == nil || len(st.Network) != 0 {
		t.Errorf("unknown values not null: %+v", st)
	}
	if _, err := json.Marshal(st); err != nil { // NaN would fail here
		t.Error(err)
	}
	if n := number(math.Inf(1)); n != nil {
		t.Error("infinity not null")
	}
}

func TestSystemRoutes(t *testing.T) {
	r := newRig(t)
	if code, body := r.do("POST", "/api/system/reboot", ""); code != 202 {
		t.Errorf("reboot: %d %s", code, body)
	}
	if code, body := r.do("POST", "/api/system/poweroff", "{}"); code != 202 {
		t.Errorf("poweroff: %d %s", code, body)
	}
	if got := strings.Join(r.power.actions, ","); got != "reboot,poweroff" {
		t.Errorf("Power got %q", got)
	}
	r.power.err = control.ErrPowerBusy
	if code, _ := r.do("POST", "/api/system/reboot", ""); code != 409 {
		t.Errorf("busy: %d, want 409", code)
	}
	r.power.err = errors.New("boom")
	if code, _ := r.do("POST", "/api/system/reboot", ""); code != 500 {
		t.Errorf("failure: %d, want 500", code)
	}
	if code, _ := r.do("POST", "/api/system/halt", ""); code != 404 {
		t.Errorf("unknown action: %d, want 404", code)
	}
	if code, body := r.do("GET", "/api/system/reboot", ""); code != 404 || !strings.Contains(body, "GET /api/system/reboot") {
		t.Errorf("GET of a system route: %d %s, want a JSON 404", code, body)
	}

	if code, _ := r.do("POST", "/api/system/restart", ""); code != 202 {
		t.Errorf("restart: %d", code)
	}
	select {
	case <-r.restarts:
	case <-time.After(time.Second):
		t.Error("Restart not called")
	}
}

func TestPagesAndUnknownRoutes(t *testing.T) {
	r := newRig(t)
	if code, body := r.do("GET", "/", ""); code != 200 || !strings.Contains(body, "/api/ws") {
		t.Errorf("placeholder: %d", code)
	}
	if code, body := r.do("GET", "/api/nothing", ""); code != 404 || !strings.Contains(body, `"error"`) {
		t.Errorf("unknown API route: %d %s", code, body)
	}
}

func TestUI(t *testing.T) {
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Store: store,
		Info:  Info{Version: "test"},
		UI: fstest.MapFS{
			"index.html":          {Data: []byte("<!doctype html><title>ui</title>")},
			"assets/index-ab1.js": {Data: []byte("console.log(1)")},
		},
	}
	h := s.Handler()
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "localhost"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	for path, want := range map[string]struct {
		code  int
		body  string
		cache string
	}{
		"/":                    {200, "<title>ui</title>", "no-cache"},
		"/assets/index-ab1.js": {200, "console.log(1)", "public, max-age=31536000, immutable"},
		"/api/info":            {200, `"version":"test"`, "no-store"},
		"/api/nothing":         {404, `"error"`, "no-store"},
		"/missing.js":          {404, "", ""}, // http.Error drops Cache-Control
	} {
		w := get(path)
		if w.Code != want.code || !strings.Contains(w.Body.String(), want.body) {
			t.Errorf("GET %s: %d %q, want %d with %q", path, w.Code, w.Body.String(), want.code, want.body)
		}
		if got := w.Header().Get("Cache-Control"); got != want.cache {
			t.Errorf("GET %s: Cache-Control %q, want %q", path, got, want.cache)
		}
	}

	req := httptest.NewRequest("POST", "/index.html", strings.NewReader("{}"))
	req.Host = "localhost"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /index.html: %d, want 405", w.Code)
	}
}

func TestWebSocket(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(r.ts.URL, "http") + "/api/ws"

	// Pages from other sites are turned away.
	_, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"http://evil.example"}}})
	if err == nil || resp == nil || resp.StatusCode != 403 {
		t.Errorf("cross-site WebSocket: err %v, resp %v", err, resp)
	}

	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	next := func() message {
		t.Helper()
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m message
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	if m := next(); m.Type != "config" || m.Config == nil {
		t.Fatalf("first message %+v, want config", m)
	}
	if m := next(); m.Type != "status" || m.Status == nil {
		t.Fatalf("second message %+v, want status", m)
	}
	if m := next(); m.Type != "status" {
		t.Fatalf("then %+v, want status every interval", m)
	}

	if _, err := r.store.Update(func(c *config.Config) error { c.LEDs.Speed = 77; return nil }); err != nil {
		t.Fatal(err)
	}
	for {
		m := next()
		if m.Type == "config" {
			if m.Config.LEDs.Speed != 77 {
				t.Errorf("pushed config has speed %d, want 77", m.Config.LEDs.Speed)
			}
			break
		}
	}
}

func TestAllowedHost(t *testing.T) {
	for host, want := range map[string]bool{
		"192.168.1.2": true, "192.168.1.2:8080": true, "[::1]:8080": true, "localhost": true,
		"pi": true, "pi.local.": true, "Pi.Local:80": true,
		"": false, "pi.example": false, "picontrol": false, "local": false,
	} {
		if got := allowedHost(host, "pi"); got != want {
			t.Errorf("allowedHost(%q) = %v, want %v", host, got, want)
		}
	}
	if allowedHost("anything", "") {
		t.Error("an empty hostname allowed a name")
	}
}

func TestStatusTraffic(t *testing.T) {
	r := newRig(t)
	code, body := r.do("GET", "/api/status", "")
	var st Status
	if code != 200 || json.Unmarshal([]byte(body), &st) != nil {
		t.Fatalf("GET /api/status: %d %s", code, body)
	}
	if len(st.Network) != 2 || *st.Network[0].RxBps != 1234 || *st.Network[0].TxBps != 57 || st.Network[1].RxBps != nil {
		t.Errorf("network %s", body)
	}
}
