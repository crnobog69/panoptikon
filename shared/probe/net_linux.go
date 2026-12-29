package probe

import (
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Local finds the default gateway on a real adapter (not a VPN) and the MAC address behind it.
func Local() Network {
	table, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return Network{}
	}
	var best Network
	metric := int(^uint(0) >> 1)
	for _, line := range strings.Split(string(table), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		m, _ := strconv.Atoi(f[6])
		gw, err := hex.DecodeString(f[2])
		if err != nil || len(gw) != 4 || m >= metric {
			continue
		}
		ip := netip.AddrFrom4([4]byte{gw[3], gw[2], gw[1], gw[0]})
		if ip.IsUnspecified() {
			continue
		}
		best, metric = Network{Gateway: ip, iface: f[0], Link: "wired"}, m
	}
	if !best.Gateway.IsValid() {
		return best
	}
	if _, err := os.Stat("/sys/class/net/" + best.iface + "/wireless"); err == nil {
		best.Link = "wifi"
	}
	if best.Router = neighbour(best.Gateway); best.Router == "" {
		Ping(best.Gateway, 300*time.Millisecond) // fills the neighbour table
		best.Router = neighbour(best.Gateway)
	}
	return best
}

func neighbour(ip netip.Addr) string {
	table, _ := os.ReadFile("/proc/net/arp")
	for _, line := range strings.Split(string(table), "\n") {
		if f := strings.Fields(line); len(f) >= 4 && f[0] == ip.String() && f[3] != "00:00:00:00:00:00" {
			return strings.ToLower(f[3])
		}
	}
	return ""
}

// Traffic returns the bytes received and sent on the adapter since it came up.
func (n Network) Traffic() (rx, tx uint64, ok bool) {
	table, _ := os.ReadFile("/proc/net/dev")
	for _, line := range strings.Split(string(table), "\n") {
		name, rest, found := strings.Cut(line, ":")
		if f := strings.Fields(rest); found && strings.TrimSpace(name) == n.iface && len(f) >= 9 {
			rx, _ = strconv.ParseUint(f[0], 10, 64)
			tx, _ = strconv.ParseUint(f[8], 10, 64)
			return rx, tx, true
		}
	}
	return 0, 0, false
}

// Running tells whether any of the named programs is open. ".exe" and case do not matter.
func Running(names []string) bool {
	if len(names) == 0 {
		return false
	}
	files, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && matches(strings.TrimSpace(string(b)), names) {
			return true
		}
	}
	return false
}

// MAC is the address of the adapter itself, by which the machine can be woken.
func (n Network) MAC() string {
	i, err := net.InterfaceByName(n.iface)
	if err != nil {
		return ""
	}
	return i.HardwareAddr.String()
}
