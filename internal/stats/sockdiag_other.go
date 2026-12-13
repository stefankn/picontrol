//go:build !linux

package stats

import (
	"errors"
	"fmt"
)

// diagTCP is only available on Linux.
func diagTCP(states uint32, ext uint8) ([]socket, error) {
	return nil, fmt.Errorf("sock_diag: %w on this OS", errors.ErrUnsupported)
}
