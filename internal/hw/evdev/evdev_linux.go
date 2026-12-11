//go:build linux

package evdev

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// eviocgrab is EVIOCGRAB, _IOW('E', 0x90, int), from linux/input.h.
const eviocgrab = 0x40044590

// Device is an input device held with an exclusive grab: while it is open,
// no other reader (systemd-logind, triggerhappy) sees its events.
type Device struct {
	f   *os.File
	buf [eventSize]byte
}

// Open opens the event node at path and grabs it. If another process
// already holds the grab, the error wraps ErrGrabbed.
func Open(path string) (*Device, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if err := unix.IoctlSetInt(int(f.Fd()), eviocgrab, 1); err != nil {
		f.Close()
		if errors.Is(err, unix.EBUSY) {
			return nil, fmt.Errorf("%s: %w", path, ErrGrabbed)
		}
		return nil, fmt.Errorf("%s: grab: %w", path, err)
	}
	return &Device{f: f}, nil
}

// Read blocks until the next event. After Close, it returns an error.
func (d *Device) Read() (Event, error) {
	if _, err := io.ReadFull(d.f, d.buf[:]); err != nil {
		return Event{}, err
	}
	return decode(d.buf[:]), nil
}

// Close releases the grab and the device, and ends a Read blocked in
// another goroutine: event nodes can be polled, so the file is in Go's
// poller.
func (d *Device) Close() error {
	return d.f.Close()
}

// CanRead opens the event node at path and closes it again, without
// grabbing it, to check that this process may read it.
func CanRead(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}
