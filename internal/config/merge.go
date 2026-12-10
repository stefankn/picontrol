package config

import (
	"encoding/json"
	"maps"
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
