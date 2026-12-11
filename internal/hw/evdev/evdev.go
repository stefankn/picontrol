// Package evdev reads key events from a Linux input device, such as the
// Pi 5's power button, through the raw event interface in /dev/input.
package evdev

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Event types and codes from linux/input-event-codes.h.
const (
	EvSyn      = 0x00
	EvKey      = 0x01
	SynDropped = 3   // the kernel's buffer overflowed; events were lost
	KeyPower   = 116 // KEY_POWER
)

// Key event values.
const (
	Released = 0
	Pressed  = 1
	Repeated = 2
)

// Event is one input_event. Its kernel timestamp is left out: callers time
// events by when they read them, on the monotonic clock.
type Event struct {
	Type  uint16
	Code  uint16
	Value int32
}

// eventSize is sizeof(struct input_event) on 64-bit Linux: a 16-byte
// timeval, then type, code and value.
const eventSize = 24

// decode reads one input_event in the machine's byte order.
func decode(b []byte) Event {
	return Event{
		Type:  binary.NativeEndian.Uint16(b[16:]),
		Code:  binary.NativeEndian.Uint16(b[18:]),
		Value: int32(binary.NativeEndian.Uint32(b[20:])),
	}
}

var (
	// ErrNotFound means no input device has the name asked for.
	ErrNotFound = errors.New("input device not found")
	// ErrGrabbed means another process holds the device's exclusive grab.
	ErrGrabbed = errors.New("another process holds the device's exclusive grab")
)

// Find returns the event node, such as /dev/input/event0, of the input
// device called name, from <root>/proc/bus/input/devices.
func Find(root, name string) (string, error) {
	f, err := os.Open(filepath.Join(root, "proc/bus/input/devices"))
	if err != nil {
		return "", err
	}
	defer f.Close()

	// Each device is a block of "X: ..." lines; blocks are separated by
	// blank lines. N names the device, H lists its handlers.
	var match bool
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			match = false
		case strings.HasPrefix(line, "N: Name="):
			match = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`) == name
		case match && strings.HasPrefix(line, "H: Handlers="):
			for h := range strings.FieldsSeq(strings.TrimPrefix(line, "H: Handlers=")) {
				if strings.HasPrefix(h, "event") {
					return "/dev/input/" + h, nil
				}
			}
			return "", fmt.Errorf("input device %q has no event handler", name)
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%w: %q", ErrNotFound, name)
}
