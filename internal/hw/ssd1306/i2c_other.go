//go:build !linux

package ssd1306

import (
	"errors"
	"fmt"
)

// Open is only available on Linux.
func Open(bus, addr int) (*Display, error) {
	return nil, fmt.Errorf("I2C: %w on this OS", errors.ErrUnsupported)
}
