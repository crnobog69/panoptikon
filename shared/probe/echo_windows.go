package probe

import (
	"encoding/binary"
	"net/netip"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	iphlpapi       = syscall.NewLazyDLL("iphlpapi.dll")
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	icmpCreateFile = iphlpapi.NewProc("IcmpCreateFile")
	icmpSendEcho   = iphlpapi.NewProc("IcmpSendEcho")
	queryCounter   = kernel32.NewProc("QueryPerformanceCounter")
	queryFrequency = kernel32.NewProc("QueryPerformanceFrequency")

	icmpOnce   sync.Once
	icmpHandle uintptr
	frequency  int64
)

type ipOptions struct {
	TTL, TOS, Flags, Size uint8
	Data                  uintptr
}

type echoReply struct {
	Address       uint32
	Status        uint32
	RoundTripTime uint32
	DataSize      uint16
	Reserved      uint16
	Data          uintptr
	Options       ipOptions
}

func counter() (v int64) { queryCounter.Call(uintptr(unsafe.Pointer(&v))); return v }

// Echo sends one ICMP echo through the Windows ICMP helper, which needs no admin rights.
func Echo(dst netip.Addr, ttl int, timeout time.Duration) Reply {
	icmpOnce.Do(func() {
		icmpHandle, _, _ = icmpCreateFile.Call()
		queryFrequency.Call(uintptr(unsafe.Pointer(&frequency)))
	})
	if !dst.Is4() || icmpHandle == 0 || icmpHandle == ^uintptr(0) {
		return Reply{Status: Unreachable}
	}
	ip := dst.As4()
	var data [32]byte
	copy(data[:], "panoptikon")
	opt := ipOptions{TTL: uint8(ttl)}
	buf := make([]byte, int(unsafe.Sizeof(echoReply{}))+len(data)+64)
	start := counter()
	n, _, _ := icmpSendEcho.Call(icmpHandle, uintptr(binary.LittleEndian.Uint32(ip[:])),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&opt)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(timeout.Milliseconds()))
	took := time.Duration(float64(counter()-start) / float64(frequency) * float64(time.Second))
	if n == 0 {
		return Reply{Status: Timeout}
	}
	r := (*echoReply)(unsafe.Pointer(&buf[0]))
	var from [4]byte
	binary.LittleEndian.PutUint32(from[:], r.Address)
	// Windows reports whole milliseconds. The counter fills in the fraction, but a busy
	// machine can wake us late, so it never moves the result past the reported millisecond.
	whole := time.Duration(r.RoundTripTime) * time.Millisecond
	rep := Reply{From: netip.AddrFrom4(from), RTT: min(max(took, whole), whole+time.Millisecond)}
	switch r.Status {
	case 0:
		rep.Status = OK
	case 11013, 11014:
		rep.Status = Expired
	case 11010:
		rep.Status = Timeout
	default:
		rep.Status = Unreachable
	}
	return rep
}
