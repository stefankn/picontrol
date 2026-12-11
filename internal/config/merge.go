package config

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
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
// of nesting. Neither argument is modified.
func mergeKnown(raw, known map[string]any) map[string]any {
	out := make(map[string]any, len(raw)+len(known))
	maps.Copy(out, raw)
	for k, kv := range known {
		rawObj, rawIsObj := out[k].(map[string]any)
		knownObj, knownIsObj := kv.(map[string]any)
		if rawIsObj && knownIsObj {
			out[k] = mergeKnown(rawObj, knownObj)
		} else {
			out[k] = kv
		}
	}
	return out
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
// looking inside objects that both have. prefix is the path so far.
func unknownKeys(known, patch map[string]any, prefix string) ValidationErrors {
	var errs ValidationErrors
	for _, k := range slices.Sorted(maps.Keys(patch)) {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		kv, ok := known[k]
		if !ok {
			errs = append(errs, FieldError{Path: path, Message: "unknown key"})
			continue
		}
		ko, kIsObj := kv.(map[string]any)
		po, pIsObj := patch[k].(map[string]any)
		if kIsObj && pIsObj {
			errs = append(errs, unknownKeys(ko, po, path)...)
		}
	}
	return errs
}

// typeError turns a JSON type mismatch into a FieldError on the field's
// path, such as "leds.brightness: must be a number".
func typeError(err error) error {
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
	path := te.Field
	if path == "" {
		path = "(root)"
	}
	return ValidationErrors{{Path: path, Message: "must be " + want}}
}
