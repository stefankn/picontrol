package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// toMap converts c to the generic form encoding/json uses for objects.
func toMap(c Config) (map[string]any, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// mergeKnown returns raw with every key from known written over it. Keys
// that only raw has (ones picontrol doesn't know) are kept, at every level
// of nesting, except inside open maps, which known replaces whole so that
// deleted entries stay deleted. Neither argument is modified.
func mergeKnown(raw, known map[string]any) map[string]any {
	return mergeKnownAt(raw, known, "")
}

func mergeKnownAt(raw, known map[string]any, prefix string) map[string]any {
	out := make(map[string]any, len(raw)+len(known))
	maps.Copy(out, raw)
	for k, kv := range known {
		path := joinPath(prefix, k)
		rawObj, rawIsObj := out[k].(map[string]any)
		knownObj, knownIsObj := kv.(map[string]any)
		if rawIsObj && knownIsObj && openMaps[path] == nil {
			out[k] = mergeKnownAt(rawObj, knownObj, path)
		} else {
			out[k] = kv
		}
	}
	return out
}

// openMaps are the objects whose keys are names the user picks, by path,
// with the fields allowed in each entry.
var openMaps = map[string]map[string]any{
	"oled.custom_pages": {"elements": []any{fieldsOf(reflect.TypeFor[OLEDElement]())}},
}

// fieldsOf returns an object with a key for each JSON field of struct t,
// for unknownKeys.
func fieldsOf(t reflect.Type) map[string]any {
	m := map[string]any{}
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.IsExported() && name != "-" {
			m[name] = nil
		}
	}
	return m
}

func joinPath(prefix, k string) string {
	if prefix == "" {
		return k
	}
	return prefix + "." + k
}

// applyPatch returns target with patch applied as a JSON merge patch
// (RFC 7396): objects merge key by key, null deletes a key, and any other
// value, arrays included, replaces the old one. Neither argument is
// modified.
func applyPatch(target, patch map[string]any) map[string]any {
	out := maps.Clone(target)
	if out == nil {
		out = map[string]any{}
	}
	for k, pv := range patch {
		switch pv := pv.(type) {
		case nil:
			delete(out, k)
		case map[string]any:
			tv, _ := out[k].(map[string]any)
			out[k] = applyPatch(tv, pv)
		default:
			out[k] = pv
		}
	}
	return out
}

// unknownKeys returns a FieldError for each key in patch that known lacks,
// looking inside objects that both have. In an open map, any name is
// allowed and each entry is checked against the map's fields; in a list of
// objects, each object is checked against known's first item. prefix is
// the path so far.
func unknownKeys(known, patch map[string]any, prefix string) ValidationErrors {
	var errs ValidationErrors
	for _, k := range slices.Sorted(maps.Keys(patch)) {
		path := joinPath(prefix, k)
		if entry := openMaps[path]; entry != nil {
			if po, ok := patch[k].(map[string]any); ok {
				for _, name := range slices.Sorted(maps.Keys(po)) {
					errs = append(errs, unknownIn(entry, po[name], path+"."+name)...)
				}
			}
			continue
		}
		kv, ok := known[k]
		if !ok {
			errs = append(errs, FieldError{Path: path, Message: "unknown key"})
			continue
		}
		errs = append(errs, unknownIn(kv, patch[k], path)...)
	}
	return errs
}

// unknownIn checks patch value pv against known value kv.
func unknownIn(kv, pv any, path string) ValidationErrors {
	switch kv := kv.(type) {
	case map[string]any:
		if po, ok := pv.(map[string]any); ok {
			return unknownKeys(kv, po, path)
		}
	case []any:
		ko, kIsObj := firstObject(kv)
		pl, pIsList := pv.([]any)
		if !kIsObj || !pIsList {
			return nil
		}
		var errs ValidationErrors
		for i, item := range pl {
			if po, ok := item.(map[string]any); ok {
				errs = append(errs, unknownKeys(ko, po, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
		return errs
	}
	return nil
}

func firstObject(l []any) (map[string]any, bool) {
	if len(l) == 0 {
		return nil, false
	}
	o, ok := l[0].(map[string]any)
	return o, ok
}

// typeError turns a JSON type mismatch into a FieldError on the field's
// path, such as "leds.brightness: must be a number".
func typeError(err error) error { return typeErrorAt(err, "") }

// typeErrorAt is typeError for a value found at prefix.
func typeErrorAt(err error, prefix string) error {
	var te *json.UnmarshalTypeError
	if !errors.As(err, &te) {
		return err
	}
	want := map[reflect.Kind]string{
		reflect.Bool: "true or false", reflect.String: "a string",
		reflect.Slice: "a list", reflect.Array: "a list",
		reflect.Map: "an object", reflect.Struct: "an object", reflect.Pointer: "true, false or null",
	}[te.Type.Kind()]
	if want == "" {
		want = "a number"
		if te.Type.Kind() >= reflect.Int && te.Type.Kind() <= reflect.Uint64 {
			want = "a whole number"
		}
	}
	path := joinPath(prefix, indexPath(te.Field))
	if path == "" {
		path = "(root)"
	}
	return ValidationErrors{{Path: path, Message: "must be " + want}}
}

// indexPath writes the list indexes in an encoding/json field path, such
// as "elements.0.size", the way validation does: "elements[0].size".
func indexPath(field string) string {
	var b strings.Builder
	for i, part := range strings.Split(field, ".") {
		if _, err := strconv.Atoi(part); err == nil && i > 0 {
			b.WriteString("[" + part + "]")
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(part)
	}
	return b.String()
}

// DecodeCustomPage reads a custom page given on its own, such as one being
// edited, at path prefix. Unknown keys and values of the wrong type are
// ValidationErrors, as in Store.Patch; the values aren't validated (see
// ValidateCustomPage).
func DecodeCustomPage(data []byte, prefix string) (OLEDCustomPage, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(&m) != nil || m == nil {
		return OLEDCustomPage{}, ValidationErrors{{Path: prefix, Message: "must be an object with elements"}}
	}
	if errs := unknownIn(openMaps["oled.custom_pages"], m, prefix); len(errs) > 0 {
		return OLEDCustomPage{}, errs
	}
	var p OLEDCustomPage
	if err := json.Unmarshal(data, &p); err != nil {
		return OLEDCustomPage{}, typeErrorAt(err, prefix)
	}
	return p, nil
}
