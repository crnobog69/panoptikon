// Package probe holds the measurements Argus and Iris share: ICMP echo, the
// path to a target, the local network and the Cloudflare speed test.
package probe

import (
	"net/netip"
	"strings"
	"time"
)

type Status int

const (
	OK          Status = iota // the target answered
	Expired                   // a router on the way answered because the TTL ran out
	Timeout                   // nothing came back in time
	Unreachable               // the network refused the packet
)

type Reply struct {
	Status Status
	From   netip.Addr
	RTT    time.Duration
}

// Millis is the round trip in milliseconds.
func (r Reply) Millis() float64 { return float64(r.RTT) / float64(time.Millisecond) }

// Ping sends one echo with a normal TTL.
func Ping(dst netip.Addr, timeout time.Duration) Reply { return Echo(dst, 64, timeout) }

// Network is what a machine can read about its own connection without admin rights.
type Network struct {
	Gateway netip.Addr
	Router  string // MAC address of the gateway, lower case
	Link    string // "wired", "wifi" or ""
	iface   string
	index   uint32
}

func (n Network) OK() bool { return n.Gateway.IsValid() && n.Router != "" }

func matches(exe string, names []string) bool {
	exe = strings.TrimSuffix(strings.ToLower(exe), ".exe")
	for _, n := range names {
		if exe == strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".exe") {
			return true
		}
	}
	return false
}
