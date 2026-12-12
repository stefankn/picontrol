package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/oled"
)

// maxVarsPatch is the largest variables patch accepted: 32 values of 256
// bytes, with room for JSON escapes.
const maxVarsPatch = 16 << 10

// maxVarsTTL is the longest ttl_s accepted: a week.
const maxVarsTTL = 7 * 24 * 3600

// varsAnswer is the answer of GET and PATCH /api/oled/vars.
type varsAnswer struct {
	Vars map[string]oled.Var `json:"vars"`
}

func (s *Server) getVars(w http.ResponseWriter, r *http.Request) {
	if s.Vars == nil {
		writeError(w, http.StatusNotFound, "no OLED variables")
		return
	}
	writeJSON(w, http.StatusOK, varsAnswer{s.Vars.List(time.Now())})
}

func (s *Server) patchVars(w http.ResponseWriter, r *http.Request) {
	if s.Vars == nil {
		writeError(w, http.StatusNotFound, "no OLED variables")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxVarsPatch))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "the patch is too large")
		return
	}
	set, ttl, wake, err := parseVarsPatch(body)
	if err == nil {
		err = s.Vars.Patch(set, ttl, time.Now())
	}
	var verrs config.ValidationErrors
	switch {
	case errors.As(err, &verrs):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid variables", "errors": verrs})
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if wake && s.Wake != nil {
		s.Wake()
	}
	// The names only: values may be private, such as what is playing.
	slog.Debug("OLED variables changed through the API", "names", slices.Sorted(maps.Keys(set)), "ttl", ttl, "wake", wake)
	writeJSON(w, http.StatusOK, varsAnswer{s.Vars.List(time.Now())})
}

// parseVarsPatch reads {"vars": {name: string or null}, "ttl_s": n,
// "wake": bool}. Each key is optional. Wrong keys and types are
// config.ValidationErrors with their paths.
func parseVarsPatch(body []byte) (set map[string]*string, ttl time.Duration, wake bool, err error) {
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil || top == nil {
		return nil, 0, false, errors.New("the patch must be a JSON object")
	}
	var errs config.ValidationErrors
	add := func(path, msg string) { errs = append(errs, config.FieldError{Path: path, Message: msg}) }
	set = map[string]*string{}
	for _, k := range slices.Sorted(maps.Keys(top)) {
		raw := top[k]
		switch k {
		case "vars":
			var vars map[string]json.RawMessage
			if json.Unmarshal(raw, &vars) != nil || vars == nil {
				add("vars", "must be an object of names to strings or null")
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(vars)) {
				if bytes.Equal(vars[name], []byte("null")) {
					set[name] = nil
					continue
				}
				var v string
				switch {
				case !config.VarNameRE.MatchString(name):
					add("vars."+name, "the name must be 1 to 32 of a-z, 0-9 and _")
				case json.Unmarshal(vars[name], &v) != nil:
					add("vars."+name, "must be a string, or null to delete it")
				default:
					set[name] = &v
				}
			}
		case "ttl_s":
			var n int
			if json.Unmarshal(raw, &n) != nil || n < 1 || n > maxVarsTTL {
				add("ttl_s", "must be a whole number of seconds from 1 to 604800 (a week)")
				continue
			}
			ttl = time.Duration(n) * time.Second
		case "wake":
			if json.Unmarshal(raw, &wake) != nil {
				add("wake", "must be true or false")
			}
		default:
			add(k, "unknown key")
		}
	}
	if len(errs) > 0 {
		return nil, 0, false, errs
	}
	return set, ttl, wake, nil
}
