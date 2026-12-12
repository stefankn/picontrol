package oled

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/stefankn/picontrol/internal/config"
)

// Limits for variables.
const (
	MaxVars        = 32
	MaxVarValueLen = 256 // bytes
)

// Vars holds the variables that scripts set through the API and custom
// pages show with {var:<name>}. They are kept in memory only. It is safe
// for several goroutines.
type Vars struct {
	mu sync.Mutex
	m  map[string]varEntry
}

type varEntry struct {
	value   string
	expires time.Time // zero: never
}

// Var is a variable as the API shows it.
type Var struct {
	Value     string     `json:"value"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// NewVars returns an empty store.
func NewVars() *Vars { return &Vars{m: map[string]varEntry{}} }

// Patch sets each variable in set to its value, or deletes it for nil.
// Values set expire after ttl, or never for 0. Control characters in values
// become spaces. If a name or value is invalid, or there would be more than
// MaxVars variables, it changes nothing and returns config.ValidationErrors
// with paths such as "vars.artist".
func (v *Vars) Patch(set map[string]*string, ttl time.Duration, now time.Time) error {
	var errs config.ValidationErrors
	add := func(path, msg string) { errs = append(errs, config.FieldError{Path: path, Message: msg}) }
	for _, name := range slices.Sorted(maps.Keys(set)) {
		path := "vars." + name
		if !config.VarNameRE.MatchString(name) {
			add(path, "the name must be 1 to 32 of a-z, 0-9 and _")
		} else if val := set[name]; val != nil && len(*val) > MaxVarValueLen {
			add(path, fmt.Sprintf("must be at most %d bytes", MaxVarValueLen))
		}
	}
	if len(errs) > 0 {
		return errs
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	v.dropExpired(now)
	next := maps.Clone(v.m)
	var expires time.Time
	if ttl > 0 {
		expires = now.Add(ttl)
	}
	for name, val := range set {
		if val == nil {
			delete(next, name)
		} else {
			next[name] = varEntry{value: clean(*val), expires: expires}
		}
	}
	if len(next) > MaxVars {
		return config.ValidationErrors{{Path: "vars", Message: fmt.Sprintf("there would be %d variables; at most %d are kept", len(next), MaxVars)}}
	}
	v.m = next
	return nil
}

// Values returns the variables that haven't expired, by name.
func (v *Vars) Values(now time.Time) map[string]string {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.dropExpired(now)
	out := make(map[string]string, len(v.m))
	for name, e := range v.m {
		out[name] = e.value
	}
	return out
}

// List returns the variables that haven't expired, with their expiry.
func (v *Vars) List(now time.Time) map[string]Var {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.dropExpired(now)
	out := make(map[string]Var, len(v.m))
	for name, e := range v.m {
		item := Var{Value: e.value}
		if !e.expires.IsZero() {
			t := e.expires.UTC()
			item.ExpiresAt = &t
		}
		out[name] = item
	}
	return out
}

// dropExpired must be called with v.mu held.
func (v *Vars) dropExpired(now time.Time) {
	maps.DeleteFunc(v.m, func(_ string, e varEntry) bool {
		return !e.expires.IsZero() && !now.Before(e.expires)
	})
}

// clean replaces control characters, such as newlines, with spaces.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
