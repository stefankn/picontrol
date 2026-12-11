//go:build linux

package ssd1306

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// i2cSlave is I2C_SLAVE from linux/i2c-dev.h.
const i2cSlave = 0x0703

// Open initialises the panel at addr on /dev/i2c-<bus>.
func Open(bus, addr int) (*Display, error) {
	dev := fmt.Sprintf("/dev/i2c-%d", bus)
	f, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w (is I2C enabled?)", err)
		}
		return nil, err
	}
	if err := unix.IoctlSetInt(int(f.Fd()), i2cSlave, addr); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: select address %#x: %w", dev, addr, err)
	}
	d, err := newDisplay(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s address %#x: %w", dev, addr, err)
	}
	return d, nil
}
