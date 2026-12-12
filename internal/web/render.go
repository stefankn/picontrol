package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/oled"
)

// maxRender is the largest render request accepted: one page of 32
// elements is a few KiB.
const maxRender = 64 << 10

// maxRenderT is the latest page time a render may ask for: an hour.
const maxRenderT = 3600 * 1000

// errUnknownPage answers a render of a page that doesn't exist.
var errUnknownPage = errors.New("no such page; give a built-in page or custom:<name> of a saved page")

// RenderAnswer is the answer of POST /api/oled/render.
type RenderAnswer struct {
	// Image is a 128×64 PNG as a data: URL.
	Image string `json:"image"`
	// Moving is whether the page has scrolling text, so that later page
	// times look different.
	Moving bool `json:"moving"`
}

// RenderPage draws the page a render request names, {"page": "mix"}, or
// the unsaved page it holds, {"custom_page": {...}}, at page time "t_ms",
// with the figures in snap, the settings in cfg and vars. Invalid requests
// are config.ValidationErrors; a page that doesn't exist is errUnknownPage.
// picontrol render uses it too.
func RenderPage(body []byte, snap oled.Snapshot, cfg config.Config, vars map[string]string) (RenderAnswer, error) {
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil || top == nil {
		return RenderAnswer{}, errors.New("the request must be a JSON object")
	}
	var errs config.ValidationErrors
	add := func(path, msg string) { errs = append(errs, config.FieldError{Path: path, Message: msg}) }

	opt := oled.Options{
		Fahrenheit: cfg.TemperatureUnit == "F",
		Scroll:     time.Duration(cfg.OLED.ScrollIntervalS) * time.Second,
		Custom:     cfg.OLED.CustomPages,
	}
	var page string
	var t time.Duration
	_, hasPage := top["page"]
	_, hasCustom := top["custom_page"]
	if hasPage == hasCustom {
		add("page", "give either page or custom_page")
	}
	for _, k := range slices.Sorted(maps.Keys(top)) {
		raw := top[k]
		switch k {
		case "page":
			if json.Unmarshal(raw, &page) != nil {
				add("page", "must be a string, such as mix or custom:home")
			}
		case "custom_page":
			p, err := config.DecodeCustomPage(raw, "custom_page")
			var verrs config.ValidationErrors
			switch {
			case errors.As(err, &verrs):
				errs = append(errs, verrs...)
			case err != nil:
				add("custom_page", err.Error())
			default:
				errs = append(errs, config.ValidateCustomPage(p, "custom_page")...)
				// The page alone, under a name no saved page can have.
				page = config.OLEDCustomPrefix + "(editing)"
				opt.Custom = map[string]config.OLEDCustomPage{"(editing)": p}
			}
		case "t_ms":
			var ms int
			if json.Unmarshal(raw, &ms) != nil || ms < 0 || ms > maxRenderT {
				add("t_ms", "must be a whole number of milliseconds from 0 to 3600000")
			}
			t = time.Duration(ms) * time.Millisecond
		default:
			add(k, "unknown key")
		}
	}
	if len(errs) > 0 {
		return RenderAnswer{}, errs
	}
	if hasPage {
		name, custom := strings.CutPrefix(page, config.OLEDCustomPrefix)
		if _, ok := cfg.OLED.CustomPages[name]; custom && !ok || !custom && !slices.Contains(config.OLEDPages, page) {
			return RenderAnswer{}, errUnknownPage
		}
	}

	snap.Vars = vars
	img, moving := oled.RenderFrame(page, snap, opt, t)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return RenderAnswer{}, err
	}
	return RenderAnswer{
		Image:  "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()),
		Moving: moving,
	}, nil
}

func (s *Server) renderOLED(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRender))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "the request is too large")
		return
	}
	var vars map[string]string
	if s.Vars != nil {
		vars = s.Vars.Values(time.Now())
	}
	ans, err := RenderPage(body, s.hub.snapshot(), s.Store.Get(), vars)
	code, resp := RenderResponse(ans, err)
	writeJSON(w, code, resp)
}

// RenderResponse returns the HTTP status and body that answer a render
// with RenderPage's results.
func RenderResponse(ans RenderAnswer, err error) (status int, body any) {
	var verrs config.ValidationErrors
	switch {
	case errors.As(err, &verrs):
		return http.StatusBadRequest, map[string]any{"error": "invalid request", "errors": verrs}
	case errors.Is(err, errUnknownPage):
		return http.StatusNotFound, map[string]string{"error": err.Error()}
	case err != nil:
		return http.StatusBadRequest, map[string]string{"error": err.Error()}
	}
	return http.StatusOK, ans
}
