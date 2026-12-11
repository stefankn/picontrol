//go:build linux

package gpio

import (
	"fmt"
	"strings"

	"github.com/warthog618/go-gpiocdev"
)

// OpenOutput requests a line on the chip with the given label as an output,
// driven to initial from the start.
func OpenOutput(chipLabel string, offset int, consumer string, initial bool) (Line, error) {
	chip, err := openChip(chipLabel)
	if err != nil {
		return nil, err
	}
	// The line stays requested after the chip is closed.
	defer chip.Close()
	l, err := chip.RequestLine(offset, gpiocdev.WithConsumer(consumer), gpiocdev.AsOutput(value(initial)))
	if err != nil {
		return nil, fmt.Errorf("request %s line %d: %w", chip.Name, offset, err)
	}
	return &line{l}, nil
}

// Info describes a line of the chip with the given label without
// requesting it.
func Info(chipLabel string, offset int) (LineInfo, error) {
	chip, err := openChip(chipLabel)
	if err != nil {
		return LineInfo{}, err
	}
	defer chip.Close()
	li, err := chip.LineInfo(offset)
	if err != nil {
		return LineInfo{}, fmt.Errorf("%s line %d: %w", chip.Name, offset, err)
	}
	return LineInfo{
		Chip:     chip.Name,
		Offset:   offset,
		Used:     li.Used,
		Consumer: li.Consumer,
		Output:   li.Config.Direction == gpiocdev.LineDirectionOutput,
	}, nil
}

func openChip(label string) (*gpiocdev.Chip, error) {
	var seen []string
	for _, name := range gpiocdev.Chips() {
		c, err := gpiocdev.NewChip(name)
		if err != nil {
			seen = append(seen, name+" (cannot open: "+err.Error()+")")
			continue
		}
		if c.Label == label {
			return c, nil
		}
		seen = append(seen, name+" "+c.Label)
		c.Close()
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("no GPIO chip with label %q: no /dev/gpiochip* found", label)
	}
	return nil, fmt.Errorf("no GPIO chip with label %q; found: %s", label, strings.Join(seen, ", "))
}

type line struct{ l *gpiocdev.Line }

func (l *line) Set(on bool) error { return l.l.SetValue(value(on)) }
func (l *line) Close() error      { return l.l.Close() }

func value(on bool) int {
	if on {
		return 1
	}
	return 0
}
