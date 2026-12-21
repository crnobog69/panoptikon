package probe

import (
	"encoding/binary"
	"net/netip"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

var sequence atomic.Uint32

func checksum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	for s>>16 != 0 {
		s = s&0xffff + s>>16
	}
	return ^uint16(s)
}

// Echo sends one ICMP echo on its own socket. It prefers a raw socket (root in the Argus
// container) and falls back to the unprivileged ICMP socket Linux gives normal users.
func Echo(dst netip.Addr, ttl int, timeout time.Duration) Reply {
	fail := Reply{Status: Unreachable}
	if !dst.Is4() {
		return fail
	}
	raw := true
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.IPPROTO_ICMP)
	if err != nil {
		raw = false
		if fd, err = unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.IPPROTO_ICMP); err != nil {
			return fail
		}
		unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_RECVERR, 1)
	}
	defer unix.Close(fd)
	unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_TTL, ttl)

	tag := sequence.Add(1)
	pkt := make([]byte, 40)
	pkt[0] = 8
	binary.BigEndian.PutUint16(pkt[4:], uint16(tag>>16)^0x5041)
	binary.BigEndian.PutUint16(pkt[6:], uint16(tag))
	copy(pkt[8:], "panoptikon")
	binary.BigEndian.PutUint16(pkt[2:], checksum(pkt))
	start := time.Now()
	if err := unix.Sendto(fd, pkt, 0, &unix.SockaddrInet4{Addr: dst.As4()}); err != nil {
		return fail
	}
	mine := func(b []byte) bool { return len(b) >= 8 && string(b[4:8]) == string(pkt[4:8]) }
	buf, oob := make([]byte, 1500), make([]byte, 512)
	for {
		left := timeout - time.Since(start)
		if left <= 0 {
			return Reply{Status: Timeout}
		}
		p := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if n, err := unix.Poll(p, int(left.Milliseconds())+1); err != nil && err != unix.EINTR {
			return fail
		} else if n <= 0 {
			continue
		}
		rtt := time.Since(start)
		if p[0].Revents&unix.POLLERR != 0 {
			_, on, _, _, err := unix.Recvmsg(fd, buf, oob, unix.MSG_ERRQUEUE)
			if err != nil {
				continue
			}
			if from, kind, ok := queuedError(oob[:on]); ok {
				if kind == 11 {
					return Reply{Status: Expired, From: from, RTT: rtt}
				}
				return Reply{Status: Unreachable, From: from, RTT: rtt}
			}
			continue
		}
		n, sa, err := unix.Recvfrom(fd, buf, 0)
		if err != nil {
			continue
		}
		b := buf[:n]
		from := dst
		if in, ok := sa.(*unix.SockaddrInet4); ok {
			from = netip.AddrFrom4(in.Addr)
		}
		if raw {
			if len(b) < 20 || len(b) < int(b[0]&15)*4+8 {
				continue
			}
			b = b[int(b[0]&15)*4:]
		}
		switch {
		case b[0] == 0 && (!raw || mine(b)) && from == dst:
			return Reply{Status: OK, From: from, RTT: rtt}
		case raw && (b[0] == 11 || b[0] == 3) && len(b) >= 36:
			inner := b[8:]
			hl := int(inner[0]&15) * 4
			if len(inner) < hl+8 || !mine(inner[hl:]) {
				continue
			}
			if b[0] == 11 {
				return Reply{Status: Expired, From: from, RTT: rtt}
			}
			return Reply{Status: Unreachable, From: from, RTT: rtt}
		}
	}
}

// queuedError reads the router that reported an error to an unprivileged socket.
func queuedError(oob []byte) (netip.Addr, uint8, bool) {
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	const head = int(unsafe.Sizeof(unix.SockExtendedErr{}))
	for _, m := range msgs {
		if m.Header.Level != unix.IPPROTO_IP || m.Header.Type != unix.IP_RECVERR || len(m.Data) < head+8 {
			continue
		}
		e := (*unix.SockExtendedErr)(unsafe.Pointer(&m.Data[0]))
		if e.Origin != unix.SO_EE_ORIGIN_ICMP {
			continue
		}
		return netip.AddrFrom4([4]byte(m.Data[head+4 : head+8])), e.Type, true
	}
	return netip.Addr{}, 0, false
}
