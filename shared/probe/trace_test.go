package probe

import (
	"net/netip"
	"testing"
	"time"
)

func TestFirstHop(t *testing.T) {
	dst := netip.MustParseAddr("1.1.1.1")
	for _, x := range []struct {
		what, want string
		way        []string        // from the router on; "" stays silent
		deaf       map[string]bool // forwards packets, but does not answer a direct ping
	}{
		{"the first one", "10.243.45.5", []string{"192.168.1.1", "10.243.45.5", "10.0.0.9"}, nil},
		{"Windows, Tailscale's range", "10.253.134.153", []string{"192.168.1.1", "100.67.128.1", "10.245.250.244", "10.253.134.153"}, map[string]bool{"10.245.250.244": true}},
		{"Linux, Tailscale's range", "10.253.134.153", []string{"192.168.1.1", "", "10.245.250.244", "10.253.134.153"}, map[string]bool{"10.245.250.244": true}},
		{"nothing but Tailscale's range", "100.67.128.1", []string{"192.168.1.1", "100.67.128.1", "100.67.0.1", "10.0.0.9"}, map[string]bool{"10.0.0.9": true}},
		{"a second router at home", "10.0.0.9", []string{"192.168.1.1", "192.168.1.2", "10.0.0.9"}, nil},
		{"all silent", "invalid IP", []string{"192.168.1.1", "", ""}, nil},
	} {
		got := firstHop(netip.MustParseAddr("192.168.1.1"), dst, func(to netip.Addr, ttl int, _ time.Duration) Reply {
			switch {
			case to != dst && x.deaf[to.String()]:
				return Reply{Status: Timeout}
			case to != dst || ttl > len(x.way):
				return Reply{Status: OK, From: to}
			case x.way[ttl-1] == "":
				return Reply{Status: Timeout}
			}
			return Reply{Status: Expired, From: netip.MustParseAddr(x.way[ttl-1])}
		})
		if got.String() != x.want {
			t.Errorf("%s: %s, not %s", x.what, got, x.want)
		}
	}
}
