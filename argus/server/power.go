package server

import (
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"time"

	"panoptikon/shared/wire"
)

// Turning computers on and off. Off goes through Iris, and only if that computer allowed it
// itself; on is a magic packet, for which it has to be on a cable in the same network as Argus.

const (
	orderLife = 2 * time.Minute // an order that was not picked up by then is dropped, so it cannot hit a computer that has just come back
	wakeLife  = 3 * time.Minute
	countLife = time.Minute     // how long Iris counts before it turns off, until it says so itself
	offLife   = 4 * time.Minute // a picked up order is forgotten by then, whatever happened

	notWoken = "рачунар се није јавио три минута после сигнала"
)

type powerOrder struct {
	asked, sent, end time.Time // end: when the computer goes off
	cancel           bool
}

// going: the countdown has run out, there is nothing left to stop.
func (x *powerOrder) going() bool { return !x.sent.IsZero() && !time.Now().Before(x.end) }

type power struct {
	off    map[int64]*powerOrder
	wake   map[int64]time.Time
	failed map[int64]string
}

func (p *power) init() {
	if p.off == nil {
		p.off, p.wake, p.failed = map[int64]*powerOrder{}, map[int64]time.Time{}, map[int64]string{}
	}
}

// powerReport remembers what a device says about itself and answers what it should do.
// now is the clock of that device, so the time that is left does not depend on the two clocks agreeing.
func (s *Server) powerReport(dev, now int64, p *wire.Power, n wire.Net, o *wire.Orders) {
	if p == nil {
		return // an older Iris
	}
	if mac, err := net.ParseMAC(n.MAC); err == nil && len(mac) == 6 {
		s.st.db.Exec(`INSERT INTO power(dev,mac,allowed) VALUES(?,?,?) ON CONFLICT(dev) DO UPDATE SET mac=excluded.mac, allowed=excluded.allowed`, dev, mac.String(), p.Allowed)
	} else {
		s.st.db.Exec(`INSERT INTO power(dev,mac,allowed) VALUES(?,'',?) ON CONFLICT(dev) DO UPDATE SET allowed=excluded.allowed`, dev, p.Allowed)
	}
	_, account := s.readLogin()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.power.init()
	if p.Error != "" {
		s.power.failed[dev] = short(p.Error, 200)
	}
	x := s.power.off[dev]
	if x != nil && !x.sent.IsZero() {
		if left := time.Duration(p.Until-now) * time.Second; p.Until > 0 && left > 0 && left <= countLife {
			x.end = time.Now().Add(left)
		}
	}
	switch {
	case x == nil:
	case !x.sent.IsZero() && p.Until == 0 && !x.going(), !x.sent.IsZero() && (p.Error != "" || time.Since(x.end) > 30*time.Second), x.sent.IsZero() && (!p.Allowed || !account || time.Since(x.asked) > orderLife):
		delete(s.power.off, dev)
	case x.cancel:
		o.KeepOn = true
	case x.sent.IsZero():
		o.TurnOff, x.sent, x.end = true, time.Now(), time.Now().Add(countLife)
	}
}

type powerRow struct {
	mac     string
	allowed bool
}

func (s *Server) powerRows() map[int64]powerRow {
	out := map[int64]powerRow{}
	rows, err := s.st.db.Query(`SELECT dev,mac,allowed FROM power`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n int64
		var p powerRow
		if rows.Scan(&n, &p.mac, &p.allowed) == nil {
			out[n] = p
		}
	}
	return out
}

// powerView is what the page shows for a device. State: "off" or "on" is what can be asked for;
// "waiting" for the device to pick the order up, "stopping" while it counts, "cancelling", "going"
// once it cannot be stopped any more, "waking"; or nothing.
type powerView struct {
	state, failed string
	left          time.Duration // of the countdown, or until we stop waiting for it to wake
}

func (s *Server) powerOf(d, argus deviceInfo, p powerRow, account bool) (v powerView) {
	if !account || d.n == s.self {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.power.init()
	online := d.online()
	if x := s.power.off[d.n]; x != nil {
		switch {
		case x.sent.IsZero() && time.Since(x.asked) > orderLife, !x.sent.IsZero() && time.Since(x.sent) > offLife, x.going() && !online:
			delete(s.power.off, d.n)
		case x.sent.IsZero():
			v.state = "waiting"
		case x.going():
			v.state = "going"
		case x.cancel:
			v.state = "cancelling"
		default:
			v.state, v.left = "stopping", time.Until(x.end)
		}
	}
	t, woken := s.power.wake[d.n]
	switch {
	case v.state != "":
	case online:
		if d.last > t.Unix() {
			delete(s.power.wake, d.n)
			if s.power.failed[d.n] == notWoken {
				delete(s.power.failed, d.n)
			}
		}
		if p.allowed {
			v.state = "off"
		}
	case woken && time.Since(t) < wakeLife:
		v.state, v.left = "waking", wakeLife-time.Since(t)
	default:
		if woken {
			delete(s.power.wake, d.n)
			s.power.failed[d.n] = notWoken
		}
		if p.mac != "" && d.link == "wired" && d.router != 0 && d.router == argus.router {
			v.state = "on"
		}
	}
	v.failed = s.power.failed[d.n]
	return
}

func (s *Server) apiPower(r *http.Request) (any, error) {
	var p struct{ Dev, What string }
	if err := input(r, &p); err != nil {
		return nil, err
	}
	if _, account := s.readLogin(); !account {
		return nil, errors.New("прво направи налог")
	}
	all := s.devices()
	d, ok := all[p.Dev]
	if !ok || s.cfg.current().device(p.Dev) == nil {
		return nil, errors.New("нема тог уређаја")
	}
	row := s.powerRows()[d.n]
	state := s.powerOf(d, all[s.selfID], row, true).state
	switch {
	case p.What == "off" && state == "off":
		s.mu.Lock()
		s.power.off[d.n] = &powerOrder{asked: time.Now()}
		delete(s.power.failed, d.n)
		s.mu.Unlock()
	case p.What == "cancel" && (state == "waiting" || state == "stopping"):
		s.mu.Lock()
		if x := s.power.off[d.n]; x != nil && x.sent.IsZero() {
			delete(s.power.off, d.n)
		} else if x != nil {
			x.cancel = true
		}
		s.mu.Unlock()
	case p.What == "on" && (state == "on" || state == "waking"):
		if err := wake(row.mac, s.agent.Net().Gateway); err != nil {
			log.Printf("wake %s: %v", p.Dev, err)
			return nil, errors.New("сигнал за паљење није послат")
		}
		s.mu.Lock()
		s.power.wake[d.n] = time.Now()
		delete(s.power.failed, d.n)
		s.mu.Unlock()
	default:
		return nil, errors.New("то сада није могуће")
	}
	log.Printf("power: %s %s, asked from %s", p.What, p.Dev, clientIP(r))
	return M{"ok": true}, nil
}

func magic(mac string) ([]byte, error) {
	m, err := net.ParseMAC(mac)
	if err != nil || len(m) != 6 {
		return nil, errors.New("bad MAC address")
	}
	b := []byte{255, 255, 255, 255, 255, 255}
	for range 16 {
		b = append(b, m...)
	}
	return b, nil
}

// broadcast is the address that reaches everybody in the network the gateway is in.
func broadcast(nets []netip.Prefix, gateway netip.Addr) (netip.Addr, bool) {
	for _, p := range nets {
		if !p.Addr().Is4() || !p.Contains(gateway) || p.Bits() > 30 || p.Bits() == 0 {
			continue
		}
		a, host := p.Addr().As4(), uint32(1)<<(32-p.Bits())-1
		for i := range a {
			a[i] |= byte(host >> (24 - 8*i))
		}
		return netip.AddrFrom4(a), true
	}
	return netip.Addr{}, false
}

func wake(mac, gateway string) error {
	b, err := magic(mac)
	if err != nil {
		return err
	}
	gw, err := netip.ParseAddr(gateway)
	if err != nil {
		return err
	}
	var nets []netip.Prefix
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			nets = append(nets, p)
		}
	}
	to, ok := broadcast(nets, gw)
	if !ok {
		return errors.New("no network with the router " + gateway)
	}
	c, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(to, 9)))
	if err != nil {
		return err
	}
	defer c.Close()
	for i := range 3 { // a lost one would mean a computer that stays off
		if i > 0 {
			time.Sleep(100 * time.Millisecond)
		}
		if _, err := c.Write(b); err != nil {
			return err
		}
	}
	return nil
}
