package stats

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"syscall"
)

// The netlink sock_diag protocol (linux/sock_diag.h, linux/inet_diag.h),
// which tells any user the owner UID, inode and cgroup of each TCP socket,
// and on request its struct tcp_info.
// The Pi's kernel has no udp_diag, so it's used for TCP only. The parsing
// is here, without a build tag, so that it's tested on any OS.
const (
	nlmsgHdrLen = 16
	nlmError    = 2
	nlmDone     = 3
	nlmRequest  = 0x1
	nlmDump     = 0x300 // NLM_F_ROOT | NLM_F_MATCH

	sockDiagByFamily = 20
	ipprotoTCP       = 6
	tcpEstablished   = 1
	tcpListen        = 10

	// inetDiagReqLen is struct inet_diag_req_v2 and inetDiagMsgLen struct
	// inet_diag_msg, both with their 48-byte struct inet_diag_sockid.
	inetDiagReqLen = 56
	inetDiagMsgLen = 72

	inetDiagInfo     = 2  // struct tcp_info, sent when asked for in idiag_ext
	inetDiagSkV6Only = 11 // u8
	inetDiagCgroupID = 21 // u64, sent for every socket since Linux 5.9

	// The byte counters in struct tcp_info (linux/tcp.h), since Linux 4.2:
	// tcpi_bytes_acked (sent and acknowledged) and tcpi_bytes_received.
	tcpInfoBytesAcked    = 120
	tcpInfoBytesReceived = 128
	tcpInfoMinLen        = 136
)

// diagRequest is a dump request for the TCP sockets of one address family
// (AF_INET or AF_INET6) in states, a mask of 1<<state, with the
// extensions in ext, a mask of 1<<(INET_DIAG_x-1).
func diagRequest(family uint8, states uint32, ext uint8, seq uint32) []byte {
	b := make([]byte, nlmsgHdrLen+inetDiagReqLen)
	ne := binary.NativeEndian
	ne.PutUint32(b[0:], uint32(len(b)))
	ne.PutUint16(b[4:], sockDiagByFamily)
	ne.PutUint16(b[6:], nlmRequest|nlmDump)
	ne.PutUint32(b[8:], seq)
	b[16] = family
	b[17] = ipprotoTCP
	b[18] = ext
	ne.PutUint32(b[20:], states)
	return b
}

// parseDiag reads the netlink messages in one datagram of the answer to the
// request with this sequence number. done is true after NLMSG_DONE.
func parseDiag(b []byte, seq uint32) (socks []socket, done bool, err error) {
	ne := binary.NativeEndian
	for len(b) >= nlmsgHdrLen {
		n := int(ne.Uint32(b))
		if n < nlmsgHdrLen || n > len(b) {
			return socks, false, fmt.Errorf("sock_diag: message of %d bytes in %d", n, len(b))
		}
		msg, typ, msgSeq := b[nlmsgHdrLen:n], ne.Uint16(b[4:]), ne.Uint32(b[8:])
		b = b[min(align4(n), len(b)):]
		if msgSeq != seq {
			// Left over from an earlier request.
			continue
		}
		switch typ {
		case nlmDone:
			return socks, true, nil
		case nlmError:
			if len(msg) < 4 {
				return socks, false, fmt.Errorf("sock_diag: short error")
			}
			if errno := -int32(ne.Uint32(msg)); errno != 0 {
				return socks, false, fmt.Errorf("sock_diag: %w", syscall.Errno(errno))
			}
		case sockDiagByFamily:
			s, err := parseDiagMsg(msg)
			if err != nil {
				return socks, false, err
			}
			socks = append(socks, s)
		}
	}
	return socks, false, nil
}

// parseDiagMsg reads a struct inet_diag_msg and its attributes.
func parseDiagMsg(b []byte) (socket, error) {
	if len(b) < inetDiagMsgLen {
		return socket{}, fmt.Errorf("sock_diag: socket of %d bytes", len(b))
	}
	ne := binary.NativeEndian
	s := socket{
		proto: "tcp",
		state: b[1],
		port:  binary.BigEndian.Uint16(b[4:]),
		uid:   int(ne.Uint32(b[64:])),
		inode: uint64(ne.Uint32(b[68:])),
	}
	rport := binary.BigEndian.Uint16(b[6:])
	switch b[0] {
	case syscall.AF_INET:
		s.addr = netip.AddrFrom4([4]byte(b[8:12]))
		s.remote = netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[24:28])), rport)
	case 10: // AF_INET6 on Linux; syscall.AF_INET6 differs on macOS.
		s.addr = netip.AddrFrom16([16]byte(b[8:24]))
		s.remote = netip.AddrPortFrom(netip.AddrFrom16([16]byte(b[24:40])), rport)
	default:
		return socket{}, fmt.Errorf("sock_diag: address family %d", b[0])
	}
	for a := b[inetDiagMsgLen:]; len(a) >= 4; {
		n := int(ne.Uint16(a))
		if n < 4 || n > len(a) {
			break
		}
		val := a[4:n]
		switch ne.Uint16(a[2:]) {
		case inetDiagCgroupID:
			if len(val) == 8 {
				s.cgroupID = ne.Uint64(val)
			}
		case inetDiagInfo:
			if len(val) >= tcpInfoMinLen {
				s.txBytes = ne.Uint64(val[tcpInfoBytesAcked:])
				s.rxBytes = ne.Uint64(val[tcpInfoBytesReceived:])
				s.haveBytes = true
			}
		case inetDiagSkV6Only:
			if len(val) >= 1 {
				s.dualStack = val[0] == 0 && s.addr.IsUnspecified() && s.addr.Is6()
			}
		}
		a = a[min(align4(n), len(a)):]
	}
	return s, nil
}

func align4(n int) int { return (n + 3) &^ 3 }
