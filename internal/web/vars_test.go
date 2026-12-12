package web

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/oled"
)

func TestVarsRoutes(t *testing.T) {
	r := newRig(t)
	wakes := 0
	r.srv.Vars, r.srv.Wake = oled.NewVars(), func() { wakes++ }

	code, body := r.do("PATCH", "/api/oled/vars", `{"vars": {"artist": "Daft Punk", "title": "One More Time"}, "ttl_s": 600}`)
	var got varsAnswer
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil || got.Vars["artist"].Value != "Daft Punk" || got.Vars["artist"].ExpiresAt == nil {
		t.Fatalf("PATCH: %d %s", code, body)
	}
	if wakes != 0 {
		t.Error("woke the display without wake: true")
	}

	code, body = r.do("PATCH", "/api/oled/vars", `{"vars": {"title": null, "station": "Radio Pi"}, "wake": true}`)
	if code != 200 || wakes != 1 {
		t.Fatalf("PATCH with wake: %d %s, %d wakes", code, body, wakes)
	}
	code, body = r.do("GET", "/api/oled/vars", "")
	got = varsAnswer{}
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("GET: %d %s", code, body)
	}
	if _, ok := got.Vars["title"]; ok || got.Vars["station"].Value != "Radio Pi" || got.Vars["station"].ExpiresAt != nil || len(got.Vars) != 2 {
		t.Errorf("GET after delete: %s", body)
	}
	if strings.Contains(body, `"expires_at":null`) {
		t.Errorf("expires_at should be left out: %s", body)
	}
}

func TestVarsRejects(t *testing.T) {
	r := newRig(t)
	wakes := 0
	r.srv.Vars, r.srv.Wake = oled.NewVars(), func() { wakes++ }
	for _, tc := range []struct {
		name, body string
		paths      []string // nil: an error without paths
	}{
		{"not an object", `[1]`, nil},
		{"not JSON", `{"vars":`, nil},
		{"bad name and value", `{"vars": {"Artist": "x", "n": 5, "ok": "y"}, "wake": true}`, []string{"vars.Artist", "vars.n"}},
		{"bad name", `{"vars": {"Artist": "x"}}`, []string{"vars.Artist"}},
		{"long value", `{"vars": {"t": "` + strings.Repeat("a", oled.MaxVarValueLen+1) + `"}}`, []string{"vars.t"}},
		{"vars not an object", `{"vars": ["a"]}`, []string{"vars"}},
		{"ttl", `{"vars": {"a": "b"}, "ttl_s": 0}`, []string{"ttl_s"}},
		{"ttl fraction", `{"ttl_s": 1.5}`, []string{"ttl_s"}},
		{"wake", `{"wake": "yes"}`, []string{"wake"}},
		{"unknown keys", `{"var": {}, "ttl": 5}`, []string{"ttl", "var"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := r.do("PATCH", "/api/oled/vars", tc.body)
			var resp struct {
				Errors config.ValidationErrors `json:"errors"`
			}
			if code != 400 || json.Unmarshal([]byte(body), &resp) != nil {
				t.Fatalf("%d %s; want 400", code, body)
			}
			var paths []string
			for _, f := range resp.Errors {
				paths = append(paths, f.Path)
			}
			if !slices.Equal(paths, tc.paths) {
				t.Errorf("paths %v, want %v (%s)", paths, tc.paths, body)
			}
		})
	}
	if wakes != 0 || len(r.srv.Vars.List(time.Now())) != 0 {
		t.Errorf("rejected patches changed something: %d wakes, %v", wakes, r.srv.Vars.List(time.Now()))
	}
	if code, _ := r.do("PATCH", "/api/oled/vars", `{"vars": {"a": "`+strings.Repeat("a", maxVarsPatch)+`"}}`); code != 413 {
		t.Errorf("huge patch: %d, want 413", code)
	}
	if code, _ := r.do("PATCH", "/api/oled/vars", `{}`, "Content-Type", "text/plain"); code != 415 {
		t.Errorf("text/plain: %d, want 415", code)
	}
}

func TestVarsWithoutStore(t *testing.T) {
	r := newRig(t)
	if code, _ := r.do("GET", "/api/oled/vars", ""); code != 404 {
		t.Errorf("GET: %d, want 404", code)
	}
	if code, _ := r.do("PATCH", "/api/oled/vars", `{"vars": {}}`); code != 404 {
		t.Errorf("PATCH: %d, want 404", code)
	}
}
