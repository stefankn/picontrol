package oled

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
)

func str(s string) *string { return &s }

func errPaths(t *testing.T, err error) []string {
	t.Helper()
	var verrs config.ValidationErrors
	if !errors.As(err, &verrs) {
		t.Fatalf("err %v; want ValidationErrors", err)
	}
	var paths []string
	for _, f := range verrs {
		paths = append(paths, f.Path)
	}
	return paths
}

func TestVarsPatch(t *testing.T) {
	v := NewVars()
	now := time.Unix(1000, 0)
	if err := v.Patch(map[string]*string{"artist": str("A"), "title": str("T")}, 0, now); err != nil {
		t.Fatal(err)
	}
	// Merges: only the named ones change; nil deletes.
	if err := v.Patch(map[string]*string{"title": str("T2"), "artist": nil, "album": str("line\none\ttab")}, 0, now); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"title": "T2", "album": "line one tab"}
	if got := v.Values(now); !maps.Equal(got, want) {
		t.Errorf("Values = %v, want %v", got, want)
	}
	if l := v.List(now); l["title"].Value != "T2" || l["title"].ExpiresAt != nil {
		t.Errorf("List = %+v; want title T2 without expiry", l)
	}
}

func TestVarsExpire(t *testing.T) {
	v := NewVars()
	now := time.Unix(1000, 0)
	if err := v.Patch(map[string]*string{"song": str("S")}, time.Minute, now); err != nil {
		t.Fatal(err)
	}
	if err := v.Patch(map[string]*string{"station": str("R")}, 0, now); err != nil {
		t.Fatal(err)
	}
	l := v.List(now)
	if l["song"].ExpiresAt == nil || !l["song"].ExpiresAt.Equal(now.Add(time.Minute)) {
		t.Errorf("song expires at %v, want %v", l["song"].ExpiresAt, now.Add(time.Minute))
	}
	if got := v.Values(now.Add(59 * time.Second)); got["song"] != "S" {
		t.Errorf("before the TTL: %v", got)
	}
	if got := v.Values(now.Add(time.Minute)); !maps.Equal(got, map[string]string{"station": "R"}) {
		t.Errorf("after the TTL: %v", got)
	}
	// Setting it again without a TTL keeps it.
	if err := v.Patch(map[string]*string{"song": str("S2")}, 0, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := v.Values(now.Add(time.Hour)); got["song"] != "S2" {
		t.Errorf("no TTL: %v", got)
	}
}

func TestVarsRejects(t *testing.T) {
	v := NewVars()
	now := time.Unix(1000, 0)
	if err := v.Patch(map[string]*string{"keep": str("k")}, 0, now); err != nil {
		t.Fatal(err)
	}
	err := v.Patch(map[string]*string{
		"good":        str("g"),
		"Bad Name":    str("x"),
		"long":        str(strings.Repeat("a", MaxVarValueLen+1)),
		"maximum_len": str(strings.Repeat("a", MaxVarValueLen)),
	}, 0, now)
	if got := errPaths(t, err); !slices.Equal(got, []string{"vars.Bad Name", "vars.long"}) {
		t.Errorf("paths %v", got)
	}
	if got := v.Values(now); !maps.Equal(got, map[string]string{"keep": "k"}) {
		t.Errorf("a rejected patch changed the variables: %v", got)
	}
}

func TestVarsLimit(t *testing.T) {
	v := NewVars()
	now := time.Unix(1000, 0)
	set := map[string]*string{}
	for i := range MaxVars {
		set[string(rune('a'+i%26))+strings.Repeat("x", i/26)] = str("v")
	}
	if err := v.Patch(set, 0, now); err != nil {
		t.Fatal(err)
	}
	if got := errPaths(t, v.Patch(map[string]*string{"one_more": str("v")}, 0, now)); !slices.Equal(got, []string{"vars"}) {
		t.Errorf("paths %v", got)
	}
	// Deleting one in the same patch makes room.
	if err := v.Patch(map[string]*string{"one_more": str("v"), "a": nil}, 0, now); err != nil {
		t.Errorf("delete and add: %v", err)
	}
	if n := len(v.Values(now)); n != MaxVars {
		t.Errorf("%d variables, want %d", n, MaxVars)
	}
}
