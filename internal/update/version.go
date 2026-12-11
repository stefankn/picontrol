package update

import (
	"strconv"
	"strings"
)

// Newer reports whether latest is a newer release than current. Both are
// tags such as v1.2.3. Whatever follows the patch number is ignored, so a
// development build such as v0.4.0-3-gabc123-dirty counts as v0.4.0. If
// either does not parse, such as "dev", the answer is false.
func Newer(latest, current string) bool {
	l, ok := parseVersion(latest)
	if !ok {
		return false
	}
	c, ok := parseVersion(current)
	if !ok {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// parseVersion reads vMAJOR.MINOR.PATCH from the start of s.
func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	s, ok := strings.CutPrefix(s, "v")
	if !ok {
		return v, false
	}
	for i := range v {
		end := 0
		for end < len(s) && s[end] >= '0' && s[end] <= '9' {
			end++
		}
		n, err := strconv.Atoi(s[:end])
		if err != nil {
			return v, false
		}
		v[i], s = n, s[end:]
		if i < 2 {
			if s, ok = strings.CutPrefix(s, "."); !ok {
				return v, false
			}
		}
	}
	// A pre-release or a git describe suffix may follow, but no more digits.
	if s != "" && s[0] != '-' && s[0] != '+' {
		return v, false
	}
	return v, true
}
