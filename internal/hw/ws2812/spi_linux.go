//go:build linux

package ws2812

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/stefankn/picontrol/internal/hw/sysfs"
)

// spidev ioctls from linux/spi/spidev.h: _IOW('k', nr, size).
const (
	spiIocWrMode        = 0x40016b01 // u8
	spiIocWrBitsPerWord = 0x40016b03 // u8
	spiIocWrMaxSpeedHz  = 0x40046b04 // u32
)

// BufSizePath holds the largest write spidev accepts.
const BufSizePath = "/sys/module/spidev/parameters/bufsiz"

// Strip is a chain of count LEDs on a spidev device.
type Strip struct {
	f     *os.File
	count int
	buf   []byte
}

// Open opens dev, such as /dev/spidev0.0, for count LEDs: SPI mode 0, 8 bits
// per word, SPIHz.
func Open(dev string, count int) (*Strip, error) {
	if max, err := sysfs.ReadInt(BufSizePath); err == nil && FrameSize(count) > max {
		return nil, fmt.Errorf("%d LEDs need %d bytes per frame, but spidev takes at most %d (%s)",
			count, FrameSize(count), max, BufSizePath)
	}
	f, err := os.OpenFile(dev, os.O_WRONLY, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w (is SPI enabled?)", err)
		}
		return nil, err
	}
	mode, bits, hz := uint8(0), uint8(8), uint32(SPIHz)
	for _, s := range []struct {
		name string
		req  uintptr
		arg  unsafe.Pointer
	}{
		{"mode", spiIocWrMode, unsafe.Pointer(&mode)},
		{"bits per word", spiIocWrBitsPerWord, unsafe.Pointer(&bits)},
		{"speed", spiIocWrMaxSpeedHz, unsafe.Pointer(&hz)},
	} {
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), s.req, uintptr(s.arg)); errno != 0 {
			f.Close()
			return nil, fmt.Errorf("%s: set SPI %s: %w", dev, s.name, errno)
		}
	}
	return &Strip{f: f, count: count}, nil
}

// Show sends colors to the LEDs in one SPI transfer. It must hold exactly
// the strip's count of colours.
func (s *Strip) Show(colors []RGB) error {
	if len(colors) != s.count {
		return fmt.Errorf("got %d colours for %d LEDs", len(colors), s.count)
	}
	s.buf = Encode(s.buf, colors)
	_, err := s.f.Write(s.buf)
	return err
}

// Close releases the device. The LEDs keep their last colours.
func (s *Strip) Close() error { return s.f.Close() }
