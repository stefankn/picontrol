package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// TextPart is a piece of a custom page's text: a placeholder when Name is
// set, else Literal.
type TextPart struct {
	Literal string
	Name    string // one of OLEDPlaceholders
	Arg     string // after the colon: {disk:sda}
}

// ParseText splits the text of a text element into literal text and
// placeholders such as {cpu} or {disk:sda}. {{ and }} stand for { and }.
// Unknown placeholders and stray braces are errors.
func ParseText(s string) ([]TextPart, error) {
	var parts []TextPart
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			parts = append(parts, TextPart{Literal: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '{' && i+1 < len(s) && s[i+1] == '{', c == '}' && i+1 < len(s) && s[i+1] == '}':
			lit.WriteByte(c)
			i++
		case c == '}':
			return nil, errors.New("has a } without a {; write }} for a brace")
		case c == '{':
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				return nil, errors.New("has a { without a }; write {{ for a brace")
			}
			p, err := placeholder(s[i+1 : i+end])
			if err != nil {
				return nil, err
			}
			flush()
			parts = append(parts, p)
			i += end
		default:
			lit.WriteByte(c)
		}
	}
	flush()
	return parts, nil
}

// placeholder checks the inside of {…}.
func placeholder(s string) (TextPart, error) {
	name, arg, hasArg := strings.Cut(s, ":")
	if !slices.Contains(OLEDPlaceholders, name) {
		return TextPart{}, fmt.Errorf("has an unknown placeholder {%s}; known: %s", s, strings.Join(OLEDPlaceholders, ", "))
	}
	switch {
	case name == "var" && !VarNameRE.MatchString(arg):
		return TextPart{}, fmt.Errorf("{%s} needs a variable name after the colon: 1 to 32 of a-z, 0-9 and _, such as {var:artist}", s)
	case hasArg && name != "disk" && name != "var" && name != "net_rx" && name != "net_tx":
		return TextPart{}, fmt.Errorf("{%s} takes no argument", name)
	case hasArg && name == "disk" && arg == "":
		return TextPart{}, fmt.Errorf("{%s} needs a disk name after the colon, such as {disk:sda}", s)
	case hasArg && arg == "":
		return TextPart{}, fmt.Errorf("{%s} needs an interface name after the colon, such as {%s:eth0}", s, name)
	}
	return TextPart{Name: name, Arg: arg}, nil
}
