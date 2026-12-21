package probe

import (
	"context"
	"fmt"
	"math"
	"net/netip"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const maxHops = 20

type hop struct {
	from             netip.Addr
	sent             int
	rtt              []float64
	last, best, wrst float64
}

// Path measures every router on the way to dst, 30 times, one second apart. On Linux it uses
// mtr when it is installed; otherwise it does the same work itself and prints the same table.
// The first value names the tool that made the table.
func Path(ctx context.Context, dst netip.Addr, host string) (tool, text string, err error) {
	const cycles = 30
	if runtime.GOOS == "linux" {
		if bin, e := exec.LookPath("mtr"); e == nil {
			c, cancel := context.WithTimeout(ctx, 90*time.Second)
			defer cancel()
			if out, e := exec.CommandContext(c, bin, "--report", "--report-wide", "--no-dns", "--report-cycles", fmt.Sprint(cycles), dst.String()).Output(); e == nil {
				if t := cleanMTR(string(out)); t != "" {
					return "mtr", t, nil
				}
			}
		}
	}
	hops, last := make([]hop, maxHops), maxHops
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for c := range cycles {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i := range last {
			wg.Go(func() {
				time.Sleep(time.Duration(i) * 15 * time.Millisecond)
				r := Echo(dst, i+1, 900*time.Millisecond)
				mu.Lock()
				defer mu.Unlock()
				h := &hops[i]
				h.sent++
				if r.Status != OK && r.Status != Expired {
					return
				}
				h.from, h.last = r.From, r.Millis()
				h.rtt = append(h.rtt, h.last)
				if r.Status == OK {
					last = min(last, i+1)
				}
			})
		}
		wg.Wait()
		if c == cycles-1 {
			break
		}
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-tick.C:
		}
	}
	if last == maxHops { // the target never answered: cut the silent tail
		for last > 1 && len(hops[last-1].rtt) == 0 && len(hops[last-2].rtt) == 0 {
			last--
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-30s%7s%6s%7s%7s%7s%7s%7s\n", "HOST: "+host, "Loss%", "Snt", "Last", "Avg", "Best", "Wrst", "StDev")
	for i, h := range hops[:last] {
		name := "???"
		if h.from.IsValid() {
			name = h.from.String()
		}
		avg, best, wrst, dev := spread(h.rtt)
		loss := 100 * float64(h.sent-len(h.rtt)) / float64(max(h.sent, 1))
		fmt.Fprintf(&b, "%3d.|-- %-22s%6.1f%%%6d%7.1f%7.1f%7.1f%7.1f%7.1f\n", i+1, name, loss, h.sent, h.last, avg, best, wrst, dev)
	}
	return "Iris", strings.TrimRight(b.String(), "\n"), nil
}

func spread(v []float64) (avg, best, wrst, dev float64) {
	if len(v) == 0 {
		return
	}
	best = v[0]
	for _, x := range v {
		avg += x / float64(len(v))
		best, wrst = min(best, x), max(wrst, x)
	}
	for _, x := range v {
		dev += (x - avg) * (x - avg) / float64(len(v))
	}
	return avg, best, wrst, math.Sqrt(dev)
}

// cleanMTR keeps the table and drops the "Start:" line, whose time format depends on the build.
func cleanMTR(s string) string {
	if i := strings.Index(s, "HOST:"); i >= 0 {
		return strings.TrimRight(s[i:], "\n ")
	}
	return ""
}

// tailnet is the range Tailscale gives its machines. Some providers use the same one behind the
// router, and then Tailscale on Linux throws their answers away, while on Windows they arrive.
var tailnet = netip.MustParsePrefix("100.64.0.0/10")

// FirstHop finds the first address behind the router that answers a direct ping: the
// provider's side of the line. It looks on the way to dst. An address from Tailscale's range
// is taken only when there is no other, so that every device behind a router finds the same one.
func FirstHop(gateway, dst netip.Addr) netip.Addr { return firstHop(gateway, dst, Echo) }

func firstHop(gateway, dst netip.Addr, echo func(netip.Addr, int, time.Duration) Reply) (spare netip.Addr) {
	home := netip.PrefixFrom(gateway, 24).Masked()
	for ttl := 2; ttl <= 8; ttl++ {
		r := echo(dst, ttl, time.Second)
		if r.Status == Timeout {
			r = echo(dst, ttl, time.Second)
		}
		if r.Status == OK {
			break
		}
		if r.Status != Expired || home.Contains(r.From) {
			continue
		}
		got := 0
		for i := 0; i < 4 && i-got < 2; i++ { // three of four; after two misses there is no point
			if echo(r.From, 64, time.Second).Status == OK {
				got++
			}
		}
		if got < 3 {
			continue
		}
		if !tailnet.Contains(r.From) {
			return r.From
		}
		if !spare.IsValid() {
			spare = r.From
		}
	}
	return spare
}
