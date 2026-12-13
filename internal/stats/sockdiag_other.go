//go:build !linux

package stats

import (
	"errors"
	"fmt"
)

// diagTCPListeners is only available on Linux.
func diagTCPListeners() ([]socket, error) {
	return nil, fmt.Errorf("sock_diag: %w on this OS", errors.ErrUnsupported)
}
