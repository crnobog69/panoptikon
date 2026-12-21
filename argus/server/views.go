package server

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"panoptikon/shared/wire"
)

// view is the time axis of a chart: n points of step seconds.
type view struct {
	from, step int64
	n          int
}

var ranges = map[string]struct {
	step int64
	n    int
}{"h1": {30, 120}, "h6": {120, 180}, "h24": {600, 144}, "d7": {3600, 168}, "home": {300, 288}}

func viewOf(name string) (v view, err error) {
	x, ok := ranges[name]
	if !ok {
		return v, errors.New("нема тог периода")
	}
	now := time.Now().Unix()
	return view{from: now - now%x.step + x.step - x.step*int64(x.n), step: x.step, n: x.n}, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func nice(p []point, f func(point) float64) []any {
	out := make([]any, len(p))
	for i, x := range p {
		if x.ok {
			out[i] = round2(f(x))
		}
	}
	return out
}

// chart is one target for several devices. Where every packet was lost there is no ping.
func (s *Server) chart(key string, devs []deviceInfo, routers []int64, v view) ([]M, error) {
	tgt, err := s.st.target(key)
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, d := range devs {
		p, err := s.st.series(d.n, tgt, routers, v.from, v.step, v.n)
		if err != nil {
			return nil, err
		}
		ping := nice(p, func(x point) float64 { return x.Ping })
		for i := range p {
			if p[i].Loss == 100 {
				ping[i] = nil
			}
		}
		out = append(out, M{"dev": d.id, "ping": ping, "loss": nice(p, func(x point) float64 { return x.Loss })})
	}
	return out, nil
}

// present are the configured devices with data from these routers, in the config's order.
func (s *Server) present(routers []int64, from, to int64) (out []deviceInfo) {
	all := s.devices()
	for _, d := range s.cfg.current().Devices {
		i, ok := all[d.ID]
		if !ok {
			continue
		}
		var n int
		s.st.db.QueryRow(`SELECT COUNT(*) FROM (SELECT 1 FROM minute WHERE dev=? AND t>? AND t<? AND router IN `+in(routers)+` LIMIT 1)`, i.n, from-60, to).Scan(&n)
		if n > 0 {
			out = append(out, i)
		}
	}
	return out
}

func (s *Server) games(devs []deviceInfo, from, to int64) [][2]int64 {
	out := [][2]int64{}
	ids := []int64{}
	for _, d := range devs {
		ids = append(ids, d.n)
	}
	rows, err := s.st.db.Query(`SELECT a,b FROM game WHERE b>? AND a<? AND dev IN `+in(ids)+` ORDER BY a`, from, to)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var x [2]int64
		if rows.Scan(&x[0], &x[1]) == nil {
			out = append(out, x)
		}
	}
	return out
}

func (s *Server) everyRouter() (out []int64) {
	for _, r := range s.routers() {
		out = append(out, r.N)
	}
	return out
}

func (s *Server) apiHome(r *http.Request) (any, error) {
	c, now := s.cfg.current(), time.Now()
	home, routers := c.home(), s.everyRouter()
	v, _ := viewOf("home")
	y, mo, d := now.Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, now.Location()).Unix()
	devs := s.present(routers, v.from, now.Unix())
	tiles := []M{}
	for _, x := range devs {
		recent, err := s.st.sums(x.n, routers, now.Unix()-300, now.Unix()+60)
		if err != nil {
			return nil, err
		}
		today, err := s.st.sums(x.n, routers, midnight, now.Unix()+60)
		if err != nil {
			return nil, err
		}
		t := M{"dev": x.id}
		if a, ok := recent[home.Addr]; ok && x.online() && a.Lost < a.Sent {
			t["ping"] = a.Avg
		}
		if a, ok := today[home.Addr]; ok {
			t["loss"] = a.loss()
		}
		tiles = append(tiles, t)
	}
	lines, err := s.chart(home.Addr, devs, routers, v)
	if err != nil {
		return nil, err
	}
	events, err := s.eventList(now.Unix()-7*86400, now.Unix()+60)
	if err != nil {
		return nil, err
	}
	out := M{"target": home.Name, "tiles": tiles, "events": events[:min(3, len(events))],
		"chart": M{"from": v.from, "step": v.step, "n": v.n, "lines": lines, "games": s.games(devs, v.from, now.Unix())}}
	for _, x := range events {
		if x["open"] == true {
			out["open"] = x
			break
		}
	}
	if d := s.lastSpeed(); d != nil {
		out["speed"] = d
	}
	return out, nil
}

// lastSpeed is the newest successful test, Argus's own first.
func (s *Server) lastSpeed() M {
	var t int64
	var id string
	var down, up float64
	if s.st.db.QueryRow(`SELECT speed.t,device.id,down,up FROM speed JOIN device ON device.n=speed.dev WHERE state='ok' ORDER BY dev=? DESC, t DESC LIMIT 1`, s.self).Scan(&t, &id, &down, &up) != nil ||
		s.cfg.current().device(id) == nil {
		return nil
	}
	return M{"dev": id, "t": t, "down": down, "up": up}
}

func (s *Server) apiPing(r *http.Request) (any, error) {
	l, err := s.pick(r.FormValue("loc"))
	if err != nil {
		return nil, err
	}
	v, err := viewOf(r.FormValue("range"))
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	routers, n := l.numbers(), l.newest()
	devs := s.present(routers, v.from, now)
	isp := n.Hop
	if k := s.ispFor(n.MAC); k != "" {
		isp = k
	}
	list := []M{{"key": wire.KeyRouter, "addr": n.Gateway}, {"key": wire.KeyISP, "addr": isp}}
	for _, t := range s.cfg.current().Targets {
		list = append(list, M{"key": t.Addr, "addr": t.Addr})
	}
	rows := []M{}
	period, recent := map[string]map[string]sum{}, map[string]map[string]sum{}
	for _, d := range devs {
		if period[d.id], err = s.st.sums(d.n, routers, v.from, now+60); err != nil {
			return nil, err
		}
		if recent[d.id], err = s.st.sums(d.n, routers, now-300, now+60); err != nil {
			return nil, err
		}
	}
	for _, t := range list {
		key := t["key"].(string)
		t["name"] = s.targetName(key, n.MAC)
		if t["lines"], err = s.chart(key, devs, routers, v); err != nil {
			return nil, err
		}
		for _, d := range devs {
			x, ok := period[d.id][key]
			if !ok {
				continue
			}
			row := M{"key": key, "name": t["name"], "dev": d.id, "avg": x.Avg, "max": x.Max, "loss": x.loss(), "dead": x.Lost == x.Sent}
			if y, ok := recent[d.id][key]; ok && y.Lost < y.Sent {
				row["now"] = y.Avg
			}
			rows = append(rows, row)
		}
	}
	return M{"loc": l.ID, "from": v.from, "step": v.step, "n": v.n, "targets": list, "rows": rows, "games": s.games(devs, v.from, now)}, nil
}

// ---------- events ----------

func (s *Server) idByNumber() map[int64]string {
	out := map[int64]string{}
	for id, d := range s.devices() {
		out[d.n] = id
	}
	return out
}

func (s *Server) eventList(from, to int64) ([]M, error) {
	list, err := s.st.events(from, to)
	if err != nil {
		return nil, err
	}
	names := s.idByNumber()
	out := []M{}
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, s.eventView(list[i], names))
	}
	return out, nil
}

func (s *Server) eventView(g group, names map[int64]string) M {
	mac := s.mac(g.router)
	devs := []string{}
	for _, d := range g.devs {
		if s.cfg.current().device(names[d]) != nil {
			devs = append(devs, names[d])
		}
	}
	return M{"id": g.n, "a": g.a, "b": g.b, "open": g.open, "devs": devs, "loc": s.placeName(mac), "where": s.whereText(g.place, g.down, mac),
		"jump": g.isJump(), "up": g.up, "loss": g.loss, "peak": g.peak, "game": g.game}
}

func (s *Server) apiEvents(r *http.Request) (any, error) {
	now := time.Now().Unix()
	list, err := s.eventList(now-7*86400, now+60)
	return M{"events": list}, err
}

func (s *Server) apiEvent(r *http.Request) (any, error) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	none := errors.New("тог догађаја нема")
	var a, b int64
	if s.st.db.QueryRow(`SELECT a,b FROM event WHERE n=?`, id).Scan(&a, &b) != nil {
		return nil, none
	}
	list, err := s.st.events(a-3600, b+3600)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(g group) bool {
		return slices.ContainsFunc(g.all, func(e event) bool { return e.n == id })
	})
	if i < 0 {
		return nil, none
	}
	g := list[i]
	now := time.Now().Unix()
	from, to := g.a-480, min(g.b+480, now)
	v := view{from: from - from%60, step: wire.Slot}
	if from < now-int64(keepFine/time.Second) {
		v.step = 60
	}
	for (to-v.from)/v.step > 720 {
		v.step *= 6
	}
	v.from -= v.from % v.step
	v.n = int((to-v.from)/v.step) + 1

	routers, mac := []int64{g.router}, s.mac(g.router)
	devs := s.present(routers, g.a, g.b)
	key := s.cfg.current().home().Addr
	if k := g.single(); k != g.place {
		key = k
	}
	lines, err := s.chart(key, devs, routers, v)
	if err != nil {
		return nil, err
	}
	keys := []string{wire.KeyRouter, wire.KeyISP}
	for _, t := range s.cfg.current().Targets {
		keys = append(keys, t.Addr)
	}
	all := map[string]map[string]sum{}
	ids := []string{}
	for _, d := range devs {
		ids = append(ids, d.id)
		if all[d.id], err = s.st.sums(d.n, routers, g.a, g.b); err != nil {
			return nil, err
		}
		for k := range all[d.id] { // targets that have left the config since
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	table := []M{}
	for _, k := range keys {
		cells, some := []any{}, false
		for _, d := range devs {
			x, ok := all[d.id][k]
			if !ok {
				cells = append(cells, nil)
				continue
			}
			some = true
			cells = append(cells, M{"loss": x.loss(), "max": x.Max})
		}
		if some {
			table = append(table, M{"key": k, "name": s.targetName(k, mac), "cells": cells})
		}
	}
	out := s.eventView(g, s.idByNumber())
	out["target"], out["seen"], out["table"], out["traces"] = s.targetName(key, mac), ids, table, s.traces(g.router, g.a, g.b)
	numbers, best := []int64{}, s.st.capacity(routers)
	for _, d := range devs {
		numbers = append(numbers, d.n)
	}
	traffic, err := s.st.loadDuring(routers, numbers, g.devs, g.a, g.b, best)
	if err != nil {
		return nil, err
	}
	if traffic.ok {
		out["load"] = M{"down": traffic.down, "up": traffic.up, "full": traffic.full(best)}
	}
	out["chart"] = M{"from": v.from, "step": v.step, "n": v.n, "lines": lines, "games": s.games(devs, v.from, to)}
	return out, nil
}

// traces are the paths measured behind a router during an event or right after it began.
func (s *Server) traces(router, a, b int64) []M {
	out := []M{}
	rows, err := s.st.db.Query(`SELECT device.id,t,tool,text FROM trace JOIN device ON device.n=dev WHERE trace.router=? AND t>=? AND t<=? ORDER BY t LIMIT 6`, router, a-30, b+90)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, tool, txt string
		var t int64
		if rows.Scan(&id, &t, &tool, &txt) == nil {
			out = append(out, M{"dev": id, "t": t, "tool": tool, "text": txt})
		}
	}
	return out
}

// ---------- speed tests ----------

func (s *Server) known(id string) (deviceInfo, error) {
	d, ok := s.devices()[id]
	if !ok || s.cfg.current().device(id) == nil {
		return d, errors.New("нема тог уређаја")
	}
	return d, nil
}

func (s *Server) apiSpeed(r *http.Request) (any, error) {
	id := r.FormValue("dev")
	d, err := s.known(id)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	rows, err := s.st.db.Query(`SELECT t,state,note,router,down,up,ping,ping_down,ping_up FROM speed WHERE dev=? AND (t>? OR n IN (SELECT n FROM speed WHERE dev=? ORDER BY t DESC LIMIT 8)) ORDER BY t DESC`,
		d.n, now.Unix()-7*86400, d.n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := []M{}
	for rows.Next() {
		var t, router int64
		var state, note string
		var v [5]float64
		if err := rows.Scan(&t, &state, &note, &router, &v[0], &v[1], &v[2], &v[3], &v[4]); err != nil {
			return nil, err
		}
		runs = append(runs, M{"t": t, "state": state, "note": note, "loc": s.placeName(s.mac(router)), "v": v})
	}
	out := M{"dev": id, "runs": runs, "online": d.online(), "playing": s.playing(d.router)}
	if p := s.cfg.current().plan(id); p.Enabled && p.Every > 0 {
		_, next := p.due(now)
		out["next"] = next.Unix()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.dev == d.n {
			if out["job"] = "waiting"; !j.started.IsZero() {
				out["job"] = "running"
			}
		}
	}
	return out, nil
}

// apiSpeedLive is asked a few times a second while a test runs.
func (s *Server) apiSpeedLive(r *http.Request) (any, error) {
	d, err := s.known(r.FormValue("dev"))
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.dev == d.n && !j.started.IsZero() {
			return M{"job": "running", "live": j.live}, nil
		} else if j.dev == d.n {
			return M{"job": "waiting"}, nil
		}
	}
	return M{}, nil
}

func (s *Server) apiSpeedRun(r *http.Request) (any, error) {
	id := r.FormValue("dev")
	d, err := s.known(id)
	switch {
	case err != nil:
		return nil, err
	case !d.online():
		return nil, errors.New(s.nameOf(id) + " се не јавља")
	case s.playing(d.router):
		return nil, errors.New("Gamemode је укључен")
	}
	s.enqueue(d, true)
	return M{"ok": true}, nil
}

// ---------- traffic ----------

func (s *Server) apiTraffic(r *http.Request) (any, error) {
	v, err := viewOf(r.FormValue("range"))
	if err != nil {
		return nil, err
	}
	id := r.FormValue("dev")
	d, err := s.known(id)
	if err != nil {
		return nil, err
	}
	table, peak := "traffic", ""
	if v.step >= 300 {
		table, peak = "traffic_minute", "max"
	}
	rows, err := s.st.db.Query(`SELECT (t-?)/?, SUM(rx), SUM(tx), MAX(rx`+peak+`), MAX(tx`+peak+`) FROM `+table+` WHERE dev=? AND t>=? AND t<? GROUP BY 1`,
		v.from, v.step, d.n, v.from, v.from+v.step*int64(v.n))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	down, up := make([]any, v.n), make([]any, v.n)
	var rx, tx, maxR, maxT float64
	rate := func(bytes float64) float64 { return round2(bytes * 8 / wire.Slot / 1e6) }
	for rows.Next() {
		var i int
		var a, b, c, e float64
		if err := rows.Scan(&i, &a, &b, &c, &e); err != nil {
			return nil, err
		}
		rx, tx, maxR, maxT = rx+a, tx+b, max(maxR, c), max(maxT, e)
		down[i], up[i] = rate(c), rate(e)
	}
	when := func(col string) (t int64) {
		s.st.db.QueryRow(fmt.Sprintf(`SELECT t FROM %s WHERE dev=? AND t>=? ORDER BY %s%s DESC LIMIT 1`, table, col, peak), d.n, v.from).Scan(&t)
		return t
	}
	tg := s.cfg.current().Targets[0]
	lines, err := s.chart(tg.Addr, []deviceInfo{d}, s.everyRouter(), v)
	if err != nil {
		return nil, err
	}
	return M{"dev": id, "from": v.from, "step": v.step, "n": v.n, "down": down, "up": up, "rx": rx, "tx": tx, "maxDown": rate(maxR), "maxUp": rate(maxT),
		"maxDownAt": when("rx"), "maxUpAt": when("tx"), "target": tg.Name, "lines": lines}, nil
}
