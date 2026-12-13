package stats

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// diagTCP asks the kernel for the TCP sockets in states (a mask of
// 1<<state), IPv4 and IPv6, over netlink sock_diag, with the extensions in
// ext. Any user may ask.
func diagTCP(states uint32, ext uint8) ([]socket, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, fmt.Errorf("sock_diag: %w", err)
	}
	defer unix.Close(fd)
	// A kernel that never answers mustn't hang the request.
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 2}); err != nil {
		return nil, fmt.Errorf("sock_diag: %w", err)
	}
	kernel := &unix.SockaddrNetlink{Family: unix.AF_NETLINK}
	buf := make([]byte, 64<<10)
	var all []socket
	for i, family := range []uint8{unix.AF_INET, unix.AF_INET6} {
		seq := uint32(i + 1)
		if err := unix.Sendto(fd, diagRequest(family, states, ext, seq), 0, kernel); err != nil {
			return nil, fmt.Errorf("sock_diag: %w", err)
		}
		for done := false; !done; {
			n, _, err := unix.Recvfrom(fd, buf, 0)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("sock_diag: %w", err)
			}
			var socks []socket
			socks, done, err = parseDiag(buf[:n], seq)
			if err != nil {
				return nil, err
			}
			all = append(all, socks...)
		}
	}
	return all, nil
}
