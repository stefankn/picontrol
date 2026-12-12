package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRender(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 5, 0, 0, time.UTC)
	page := `{"custom_page": {"elements": [{"type": "text", "x": 0, "y": 0, "size": 14, "text": "{var:title} {time}"}]}}`

	var out bytes.Buffer
	if err := render(strings.NewReader(page), &out, "", `{"title": "Song"}`, false, false, now); err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Image  string `json:"image"`
		Moving bool   `json:"moving"`
	}
	if err := json.Unmarshal(out.Bytes(), &ans); err != nil || !strings.HasPrefix(ans.Image, "data:image/png;base64,") {
		t.Fatalf("JSON answer %q, %v", out.String(), err)
	}

	out.Reset()
	if err := render(strings.NewReader(page), &out, "", "", true, false, now); err != nil {
		t.Fatal(err)
	}
	if img, err := png.Decode(&out); err != nil || img.Bounds().Dx() != 128 || img.Bounds().Dy() != 64 {
		t.Fatalf("PNG: %v", err)
	}

	// A saved page from a config file.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(cfgPath, []byte(`{"oled": {"custom_pages": {"home": {"elements": [{"type": "icon", "x": 0, "y": 0, "icon": "fan"}]}}}}`), 0o644)
	out.Reset()
	if err := render(strings.NewReader(`{"page": "custom:home"}`), &out, cfgPath, "", false, false, now); err != nil {
		t.Fatal(err)
	}

	// Invalid requests: an error, or with -http the API's answer.
	bad := `{"custom_page": {"elements": [{"type": "text", "x": 0, "y": 0, "size": 40}]}}`
	if err := render(strings.NewReader(bad), &out, "", "", false, false, now); err == nil || !strings.Contains(err.Error(), "custom_page.elements[0].size") {
		t.Errorf("invalid page: %v", err)
	}
	for in, status := range map[string]int{bad: 400, `{"page": "custom:gone"}`: 404, `{"page": "mix"}`: 200} {
		out.Reset()
		if err := render(strings.NewReader(in), &out, "", "", false, true, now); err != nil {
			t.Fatal(err)
		}
		var resp struct {
			Status int `json:"status"`
		}
		if json.Unmarshal(out.Bytes(), &resp) != nil || resp.Status != status {
			t.Errorf("-http %s: %s; want status %d", in, out.String(), status)
		}
	}
}
