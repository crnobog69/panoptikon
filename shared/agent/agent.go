// Package agent measures the connection of the machine it runs on: every target once a
// second, summed up in ten-second slots, with the path to the internet when packets go missing.
package agent

import (
	"context"
	"log"
	"math"
	"net/netip"
	"sync"
	"time"

	"panoptikon/shared/probe"
	"panoptikon/shared/wire"
)

const (
	pingTimeout = time.Second
	traceEvery  = 5 * time.Minute
)

var internet = netip.MustParseAddr("1.1.1.1")

type Agent struct {
	Host    string
	OnBatch func(wire.Batch)
	OnTrace func(wire.Trace)
	// Mode is asked for the manual choice: "auto", "on" or "off".
	Mode func() string

	mu       sync.Mutex
	net      wire.Net
	local    probe.Network
	seen     time.Time // when a gateway was last there
	targets  []wire.Target
	isp      string // override from the config
	programs []string
	game     bool
	slots    map[int64]*slot
	lossy    [2]int // packets lost in the last two slots, the provider's own address aside
	traced   time.Time
	alive    map[string]bool // addresses that have answered at least once
	last     map[string]answer
	rx, tx   uint64
	counted  bool
}

// answer is the latest ping that came back from a target.
type answer struct {
	sec    int64
	ms     float64
	router string
}

type slot struct {
	router string
	rows   map[string]*wire.Row
	order  []string
	lost   int // the provider's own address and targets that never answer do not count
}

func New(host string) *Agent {
	return &Agent{Host: host, slots: map[int64]*slot{}, alive: map[string]bool{}, last: map[string]answer{}, programs: []string{"cs2.exe"}, targets: []wire.Target{{Key: internet.String(), Addr: internet.String()}}}
}

// Set applies what the config says: extra targets, the provider's address and the programs
// that turn Gamemode on.
func (a *Agent) Set(targets []wire.Target, isp string, programs []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(targets) > 0 {
		a.targets = targets
	}
	a.isp, a.programs = isp, programs
}

func (a *Agent) Net() wire.Net  { a.mu.Lock(); defer a.mu.Unlock(); return a.net }
func (a *Agent) Gamemode() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.game }

// Run measures until ctx ends.
func (a *Agent) Run(ctx context.Context) {
	a.refresh()
	go a.every(ctx, 5*time.Second, a.refresh)
	go a.every(ctx, 3*time.Second, a.watchGame)
	go a.describe(ctx)
	last := time.Now()
	for ctx.Err() == nil {
		now := time.Now()
		next := now.Truncate(time.Second).Add(time.Second)
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(now)):
		}
		// after sleep or a stopped clock the open slots mean nothing
		if gap := time.Now().Round(0).Sub(last.Round(0)); gap > 6*time.Second || gap < 0 {
			a.mu.Lock()
			a.slots, a.seen, a.counted, a.lossy = map[int64]*slot{}, time.Time{}, false, [2]int{}
			a.mu.Unlock()
			a.refresh()
		}
		last = time.Now()
		a.shoot(next.Unix())
		a.close(ctx, last)
	}
}

func (a *Agent) every(ctx context.Context, d time.Duration, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f()
		}
	}
}

func (a *Agent) refresh() {
	n := probe.Local()
	mac := ""
	if n.OK() {
		mac = n.MAC()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if n.OK() {
		if n.Router != a.net.Router {
			a.net = wire.Net{Router: n.Router}
			a.counted = false
		}
		a.local, a.seen = n, time.Now()
		a.net.Gateway, a.net.Link, a.net.MAC = n.Gateway.String(), n.Link, mac
	}
}

func (a *Agent) watchGame() {
	mode := "auto"
	if a.Mode != nil {
		mode = a.Mode()
	}
	a.mu.Lock()
	programs := a.programs
	a.mu.Unlock()
	on := mode == "on" || mode != "off" && probe.Running(programs)
	a.mu.Lock()
	a.game = on
	a.mu.Unlock()
}

// describe finds out who the provider is and which of its addresses answers a ping: when the
// router changes and every six hours after that. Not while a game runs.
func (a *Agent) describe(ctx context.Context) {
	var router string
	var next time.Time
	a.every(ctx, 3*time.Second, func() {
		a.mu.Lock()
		n, l, game := a.net, a.local, a.game
		a.mu.Unlock()
		if n.Router == "" || (n.Router == router && (time.Now().Before(next) || game)) {
			return
		}
		hop := probe.FirstHop(l.Gateway, internet)
		asn, org, err := probe.Provider(ctx)
		if err != nil {
			log.Printf("provider: %v", err)
		}
		router, next = n.Router, time.Now().Add(6*time.Hour)
		if err != nil || !hop.IsValid() {
			next = time.Now().Add(2 * time.Minute)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.net.Router != n.Router {
			return
		}
		if err == nil {
			a.net.ASN, a.net.Org = asn, org
		}
		if hop.IsValid() {
			a.net.Hop = hop.String()
		}
	})
}

// shoot sends this second's pings, a tenth of a second apart so they do not queue behind each other.
func (a *Agent) shoot(sec int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// No gateway for a while means no network at all (cable out counts as loss for five
	// minutes, then the machine is simply offline).
	if a.seen.IsZero() || time.Since(a.seen) > 5*time.Minute {
		return
	}
	list := []wire.Target{{Key: wire.KeyRouter, Addr: a.net.Gateway}}
	if isp := or(a.isp, a.net.Hop); isp != "" {
		list = append(list, wire.Target{Key: wire.KeyISP, Addr: isp})
	}
	list = append(list, a.targets...)
	t := sec - sec%wire.Slot
	s := a.slots[t]
	if s == nil {
		s = &slot{router: a.net.Router, rows: map[string]*wire.Row{}}
		a.slots[t] = s
	}
	for i, tg := range list {
		addr, err := netip.ParseAddr(tg.Addr)
		if err != nil {
			continue
		}
		go func() {
			time.Sleep(time.Duration(i) * 100 * time.Millisecond)
			r := probe.Ping(addr, pingTimeout)
			a.mu.Lock()
			defer a.mu.Unlock()
			row := s.rows[tg.Key]
			if row == nil {
				row = &wire.Row{Key: tg.Key}
				s.rows[tg.Key] = row
				s.order = append(s.order, tg.Key)
			}
			row.Sent++
			if r.Status != probe.OK {
				row.Lost++
				if a.alive[tg.Addr] && tg.Key != wire.KeyISP {
					s.lost++
				}
				return
			}
			a.alive[tg.Addr] = true
			ms, got := r.Millis(), float64(row.Sent-row.Lost)
			if got == 1 || ms < row.Min {
				row.Min = ms
			}
			row.Max = max(row.Max, ms)
			row.Avg += (ms - row.Avg) / got
			row.Pings = append(row.Pings, math.Round(ms*100)/100)
			a.jitter(row, tg.Addr, answer{sec, ms, s.router})
		}()
	}
}

// jitter adds the difference from the ping before. A lost one in between is passed over, but
// after a longer break or behind another router the two have nothing to do with each other.
// a.mu is held.
func (a *Agent) jitter(row *wire.Row, addr string, now answer) {
	was, ok := a.last[addr]
	a.last[addr] = now
	if ok && was.router == now.router && now.sec > was.sec && now.sec-was.sec <= wire.Slot {
		row.Jitter += math.Abs(now.ms - was.ms)
		row.Pairs++
	}
}

func or(a, b string) string {
	if a != "" && a != "auto" {
		return a
	}
	return b
}

// close hands over every slot whose last ping has had time to come back.
func (a *Agent) close(ctx context.Context, now time.Time) {
	a.mu.Lock()
	var out []wire.Batch
	for t, s := range a.slots {
		if now.Unix() < t+wire.Slot+2 {
			continue
		}
		delete(a.slots, t)
		if len(s.rows) == 0 {
			continue
		}
		b := wire.Batch{T: t, Router: s.router, Gamemode: a.game}
		for _, k := range s.order {
			b.Rows = append(b.Rows, *s.rows[k])
		}
		if rx, tx, ok := a.local.Traffic(); ok {
			if a.counted && rx >= a.rx && tx >= a.tx {
				b.RX, b.TX = rx-a.rx, tx-a.tx
			}
			a.rx, a.tx, a.counted = rx, tx, true
		}
		a.lossy = [2]int{a.lossy[1], s.lost}
		out = append(out, b)
	}
	trace := a.lossy[0]+a.lossy[1] >= 2 && time.Since(a.traced) > traceEvery && len(out) > 0
	router := a.net.Router
	if trace {
		a.traced = time.Now()
	}
	a.mu.Unlock()
	for _, b := range out {
		a.OnBatch(b)
	}
	if trace && a.OnTrace != nil {
		go func() {
			start := time.Now()
			tool, text, err := probe.Path(ctx, internet, a.Host)
			if err == nil {
				a.OnTrace(wire.Trace{T: start.Unix(), Router: router, Tool: tool, Text: text})
			}
		}()
	}
}
