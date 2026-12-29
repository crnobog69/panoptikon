package probe

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var sendARP = iphlpapi.NewProc("SendARP")

// Local finds the default gateway on a real adapter (not a VPN) and the MAC address behind it.
func Local() Network {
	const flags = windows.GAA_FLAG_INCLUDE_GATEWAYS | windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST | windows.GAA_FLAG_SKIP_DNS_SERVER
	size := uint32(32 << 10)
	var buf []byte
	for range 4 {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_INET, flags, 0, (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if err != windows.ERROR_BUFFER_OVERFLOW {
			return Network{}
		}
	}
	var best Network
	metric := ^uint32(0)
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
		if a.OperStatus != windows.IfOperStatusUp || (a.IfType != windows.IF_TYPE_ETHERNET_CSMACD && a.IfType != windows.IF_TYPE_IEEE80211) || a.Ipv4Metric >= metric {
			continue
		}
		for g := a.FirstGatewayAddress; g != nil; g = g.Next {
			ip, ok := netip.AddrFromSlice(g.Address.IP().To4())
			if !ok || ip.IsUnspecified() {
				continue
			}
			best = Network{Gateway: ip, Link: "wired", index: a.IfIndex}
			if a.IfType == windows.IF_TYPE_IEEE80211 {
				best.Link = "wifi"
			}
			metric = a.Ipv4Metric
			break
		}
	}
	if !best.Gateway.IsValid() {
		return best
	}
	var mac [8]byte
	n := uint32(len(mac))
	ip := best.Gateway.As4()
	if r, _, _ := sendARP.Call(uintptr(binary.LittleEndian.Uint32(ip[:])), 0, uintptr(unsafe.Pointer(&mac[0])), uintptr(unsafe.Pointer(&n))); r == 0 && n == 6 {
		best.Router = fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5])
	}
	return best
}

// Traffic returns the bytes received and sent on the adapter since it came up.
func (n Network) Traffic() (rx, tx uint64, ok bool) {
	row := windows.MibIfRow2{InterfaceIndex: n.index}
	if n.index == 0 || windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row) != nil {
		return 0, 0, false
	}
	return row.InOctets, row.OutOctets, true
}

// Running tells whether any of the named programs is open. ".exe" and case do not matter.
func Running(names []string) bool {
	if len(names) == 0 {
		return false
	}
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
		if matches(syscall.UTF16ToString(e.ExeFile[:]), names) {
			return true
		}
	}
	return false
}

// MAC is the address of the adapter itself, by which the machine can be woken.
func (n Network) MAC() string {
	i, err := net.InterfaceByIndex(int(n.index))
	if err != nil {
		return ""
	}
	return i.HardwareAddr.String()
}
