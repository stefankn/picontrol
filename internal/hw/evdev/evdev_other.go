//go:build !linux

package evdev

import (
	"errors"
	"fmt"
)

// Device is an input device; it can only be opened on Linux.
type Device struct{}

// Open is only available on Linux.
func Open(path string) (*Device, error) {
	return nil, fmt.Errorf("evdev: %w on this OS", errors.ErrUnsupported)
}

// Read is only available on Linux.
func (d *Device) Read() (Event, error) {
	return Event{}, fmt.Errorf("evdev: %w on this OS", errors.ErrUnsupported)
}

// Close is only available on Linux.
func (d *Device) Close() error { return nil }

// CanRead is only available on Linux.
func CanRead(path string) error {
	return fmt.Errorf("evdev: %w on this OS", errors.ErrUnsupported)
}
