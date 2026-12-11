//go:build !linux

package gpio

import (
	"errors"
	"fmt"
)

// OpenOutput is only available on Linux.
func OpenOutput(chipLabel string, offset int, consumer string, initial bool) (Line, error) {
	return nil, fmt.Errorf("GPIO: %w on this OS", errors.ErrUnsupported)
}

// Info is only available on Linux.
func Info(chipLabel string, offset int) (LineInfo, error) {
	return LineInfo{}, fmt.Errorf("GPIO: %w on this OS", errors.ErrUnsupported)
}
