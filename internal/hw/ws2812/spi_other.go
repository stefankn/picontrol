//go:build !linux

package ws2812

import (
	"errors"
	"fmt"
)

// BufSizePath holds the largest write spidev accepts.
const BufSizePath = "/sys/module/spidev/parameters/bufsiz"

// Strip is a chain of LEDs on a spidev device. Only available on Linux.
type Strip struct{}

// Open is only available on Linux.
func Open(dev string, count int) (*Strip, error) {
	return nil, fmt.Errorf("SPI: %w on this OS", errors.ErrUnsupported)
}

// Show is only available on Linux.
func (s *Strip) Show(colors []RGB) error { return errors.ErrUnsupported }

// Close is only available on Linux.
func (s *Strip) Close() error { return nil }
