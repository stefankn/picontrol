package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/oled"
)

// decodeRender reads a render answer's PNG.
func decodeRender(t *testing.T, body string) (*image.Gray, bool) {
	t.Helper()
	var ans RenderAnswer
	if err := json.Unmarshal([]byte(body), &ans); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	data, ok := strings.CutPrefix(ans.Image, "data:image/png;base64,")
	if !ok {
		t.Fatalf("image is not a PNG data URL: %.40s", ans.Image)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	g, ok := img.(*image.Gray)
	if !ok || g.Bounds() != image.Rect(0, 0, 128, 64) {
		t.Fatalf("image is %T %v; want 128×64 grey", img, img.Bounds())
	}
	return g, ans.Moving
}

func TestRender(t *testing.T) {
	r := newRig(t)
	r.srv.Vars = oled.NewVars()
	title := "A title much too long for the little screen"
	if err := r.srv.Vars.Patch(map[string]*string{"title": &title}, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	page := `{"elements": [{"type": "text", "x": 0, "y": 20, "size": 14, "text": "{var:title}", "overflow": "scroll"}]}`
	if code, body := r.do("PATCH", "/api/config", `{"oled": {"custom_pages": {"radio": `+page+`}}}`); code != 200 {
		t.Fatalf("saving a page: %d %s", code, body)
	}
	snap := r.srv.Status.Sample()
	snap.Vars = map[string]string{"title": title}
	cfg := r.store.Get()
	opt := oled.Options{Scroll: 3 * time.Second, Custom: cfg.OLED.CustomPages}

	// A built-in page matches what the display would draw.
	code, body := r.do("POST", "/api/oled/render", `{"page": "mix"}`)
	if code != 200 {
		t.Fatalf("mix: %d %s", code, body)
	}
	img, moving := decodeRender(t, body)
	if want := oled.Render("mix", snap, opt, 0); !bytes.Equal(img.Pix, want.Pix) || moving {
		t.Errorf("mix differs from oled.Render, or moving %v", moving)
	}

	// A saved page, and the same page unsaved, at a later time.
	code, body = r.do("POST", "/api/oled/render", `{"page": "custom:radio", "t_ms": 3000}`)
	if code != 200 {
		t.Fatalf("saved page: %d %s", code, body)
	}
	saved, moving := decodeRender(t, body)
	if want := oled.Render("custom:radio", snap, opt, 3*time.Second); !bytes.Equal(saved.Pix, want.Pix) || !moving {
		t.Errorf("saved page differs from oled.Render, or not moving")
	}
	code, body = r.do("POST", "/api/oled/render", `{"custom_page": `+page+`, "t_ms": 3000}`)
	if code != 200 {
		t.Fatalf("unsaved page: %d %s", code, body)
	}
	if unsaved, _ := decodeRender(t, body); !bytes.Equal(unsaved.Pix, saved.Pix) {
		t.Error("an unsaved page draws differently from the same page saved")
	}
	if code, body = r.do("POST", "/api/oled/render", `{"custom_page": `+page+`}`); code != 200 {
		t.Fatalf("t_ms left out: %d %s", code, body)
	}
	if start, _ := decodeRender(t, body); bytes.Equal(start.Pix, saved.Pix) {
		t.Error("t_ms made no difference to scrolling text")
	}
}

func TestRenderRejects(t *testing.T) {
	r := newRig(t)
	for _, tc := range []struct {
		name, body string
		code       int
		paths      []string
	}{
		{"not an object", `[1]`, 400, nil},
		{"neither", `{"t_ms": 5}`, 400, []string{"page"}},
		{"both", `{"page": "mix", "custom_page": {"elements": []}}`, 400, []string{"page"}},
		{"bad t", `{"page": "mix", "t_ms": -1}`, 400, []string{"t_ms"}},
		{"unknown key", `{"page": "mix", "rotation": 180}`, 400, []string{"rotation"}},
		{"invalid element", `{"custom_page": {"elements": [{"type": "text", "x": 0, "y": 0, "size": 40, "text": "{nope}"}]}}`, 400,
			[]string{"custom_page.elements[0].size", "custom_page.elements[0].text"}},
		{"unknown element key", `{"custom_page": {"elements": [{"type": "text", "x": 0, "y": 0, "szie": 12}]}}`, 400,
			[]string{"custom_page.elements[0].szie"}},
		{"unknown built-in", `{"page": "weather"}`, 404, nil},
		{"unknown custom", `{"page": "custom:gone"}`, 404, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := r.do("POST", "/api/oled/render", tc.body)
			if code != tc.code {
				t.Fatalf("%d %s; want %d", code, body, tc.code)
			}
			var resp struct {
				Errors config.ValidationErrors `json:"errors"`
			}
			json.Unmarshal([]byte(body), &resp)
			var paths []string
			for _, f := range resp.Errors {
				paths = append(paths, f.Path)
			}
			if !slices.Equal(paths, tc.paths) {
				t.Errorf("paths %v, want %v", paths, tc.paths)
			}
		})
	}
	if code, _ := r.do("POST", "/api/oled/render", `{"page": "`+strings.Repeat("a", maxRender)+`"}`); code != 413 {
		t.Errorf("huge request: %d, want 413", code)
	}
}

func TestAllowedMatchesConfig(t *testing.T) {
	a := AllowedValues()
	if !slices.Equal(a.OLEDIcons, config.OLEDIcons) || !slices.Equal(a.OLEDPlaceholders, config.OLEDPlaceholders) ||
		!slices.Equal(a.OLEDElementTypes, config.OLEDElementTypes) || !slices.Equal(a.OLEDBarValues, config.OLEDBarValues) {
		t.Error("allowed lists differ from config's")
	}
	if !slices.Equal(a.OLEDTextAligns, []string{"left", "center", "right"}) || !slices.Equal(a.OLEDTextOverflows, []string{"clip", "scroll", "shrink"}) {
		t.Errorf("aligns %v, overflows %v", a.OLEDTextAligns, a.OLEDTextOverflows)
	}
	if slices.Contains(config.OLEDTextAligns, "left") && config.OLEDTextAligns[0] != "" {
		t.Error("config.OLEDTextAligns was changed by AllowedValues")
	}
}
