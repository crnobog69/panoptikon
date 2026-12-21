package server

import (
	"database/sql"
	"log"
	"math"
	"strings"

	"panoptikon/shared/wire"
)

// Places an event can point to. They say where packets were lost, as far as the pings show it.
const (
	placeLAN  = "lan"  // already on the way to the router
	placeISP  = "isp"  // the router answers, several targets behind it do not
	placeOne  = "one:" // a single target, followed by its key
	placeFull = "up"   // no loss to speak of, but the ping jumped while the upload was full
	placePing = "ping" // the ping jumped and the upload was not full
)

const (
	window    = 60 // seconds looked at together
	minLost   = 2  // one lost packet a minute happens on every line
	minLoss   = 2.0
	calm      = 120 // seconds without loss that end an event
	warmSlots = 30  // slots before the usual ping counts as known
)

// watcher follows the batches of one device, oldest first, and decides when an event starts
// and ends.
type watcher struct {
	dev    int64
	recent []wire.Batch
	usual  map[string]*usual
	open   *event
}

type usual struct {
	ping float64
	n    int
}

type event struct {
	n, dev, router int64
	place          string
	down           bool
	a, b           int64
	loss, peak, up float64
	game           bool
}

func (s *store) watcher(dev int64) *watcher {
	w := &watcher{dev: dev, usual: map[string]*usual{}}
	e := &event{dev: dev}
	err := s.db.QueryRow(`SELECT n,router,place,down,a,b,loss,peak,up,game FROM event WHERE dev=? AND open=1 ORDER BY n DESC LIMIT 1`, dev).
		Scan(&e.n, &e.router, &e.place, &e.down, &e.a, &e.b, &e.loss, &e.peak, &e.up, &e.game)
	if err == nil {
		w.open = e
	}
	rows, err := s.db.Query(`SELECT k.key, AVG(av), COUNT(*) FROM fine JOIN target k ON k.n=tgt WHERE dev=? AND lost=0 AND t>(SELECT MAX(t) FROM fine WHERE dev=?)-7200 GROUP BY tgt`, dev, dev)
	if err != nil {
		return w
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		u := &usual{}
		if rows.Scan(&k, &u.ping, &u.n) == nil {
			w.usual[k] = u
		}
	}
	return w
}

// verdict judges one minute of rows.
type verdict struct {
	place string
	down  bool
	loss  float64 // average over the targets behind the router
}

func judge(rows map[string]*sum, known func(key string) bool) (v verdict) {
	bad := func(x *sum) bool { return x != nil && x.Lost >= minLost && x.loss() >= minLoss }
	var lossy []string
	behind, dead := 0, 0
	for k, x := range rows {
		if k == wire.KeyRouter || k == wire.KeyISP || !known(k) {
			continue
		}
		behind++
		v.loss += x.loss()
		if x.Lost == x.Sent {
			dead++
		}
		if bad(x) {
			lossy = append(lossy, k)
		}
	}
	if behind > 0 {
		v.loss /= float64(behind)
	}
	router, isp := rows[wire.KeyRouter], rows[wire.KeyISP]
	switch {
	case known(wire.KeyRouter) && bad(router) && router.loss() >= 0.4*v.loss:
		v.place, v.loss = placeLAN, max(v.loss, router.loss())
	case len(lossy) >= 2, len(lossy) == 1 && (behind == 1 || known(wire.KeyISP) && bad(isp) || !alone(rows, lossy[0], known)):
		v.place, v.down = placeISP, dead == behind
	case len(lossy) == 1:
		v.place, v.loss = placeOne+lossy[0], rows[lossy[0]].loss()
	}
	return v
}

// alone tells whether the trouble is with this target only. When all the others together lose
// 0.4 of what it does or more, it is somewhere before them, even if none of them alone lost much.
func alone(rows map[string]*sum, key string, known func(key string) bool) bool {
	var rest sum
	for k, x := range rows {
		if k != key && k != wire.KeyRouter && known(k) {
			rest.Sent, rest.Lost = rest.Sent+x.Sent, rest.Lost+x.Lost
		}
	}
	return rest.Sent == 0 || rows[key] == nil || rest.loss() < 0.4*rows[key].loss()
}

// next takes one batch. busy means a speed test was filling the line, which says nothing
// about the line itself. It returns the event if one is open or has just ended.
func (s *store) next(w *watcher, b wire.Batch, busy bool) (e *event, started bool) {
	if n := len(w.recent); n > 0 && (b.T <= w.recent[n-1].T || b.Router != w.recent[n-1].Router || busy) {
		w.recent = nil
	}
	if w.open != nil {
		if r, err := s.router(b.Router); err != nil || r != w.open.router || busy {
			s.finish(w)
		}
	}
	if busy {
		return nil, false
	}
	keep := w.recent[:0]
	for _, x := range w.recent {
		if x.T > b.T-window {
			keep = append(keep, x)
		}
	}
	w.recent = append(keep, b)
	known := func(k string) bool { return w.usual[k] != nil }
	rows := map[string]*sum{}
	for _, x := range w.recent {
		for _, r := range x.Rows {
			t := rows[r.Key]
			if t == nil {
				t = &sum{}
				rows[r.Key] = t
			}
			t.Avg += r.Avg * float64(r.Sent-r.Lost)
			t.Sent, t.Lost = t.Sent+r.Sent, t.Lost+r.Lost
		}
	}
	v := judge(rows, known)

	// a jump: every target behind the router far above its usual ping for the whole minute
	high, targets := 0, 0
	for _, r := range b.Rows {
		u := w.usual[r.Key]
		if r.Lost == r.Sent || r.Key == wire.KeyRouter || r.Key == wire.KeyISP {
			continue
		}
		if targets++; u != nil && u.n >= warmSlots && r.Avg > max(2.5*u.ping, u.ping+30) {
			high++
		}
	}
	jump := targets > 0 && high == targets
	for _, r := range b.Rows {
		if r.Lost == r.Sent || jump {
			continue
		}
		u := w.usual[r.Key]
		if u == nil {
			u = &usual{ping: r.Avg}
			w.usual[r.Key] = u
		}
		if u.n++; r.Avg < 2*u.ping+5 {
			u.ping += (r.Avg - u.ping) / math.Min(float64(u.n), 360)
		}
	}

	now := false // does this very slot belong to an event
	for _, r := range b.Rows {
		now = now || r.Lost > 0 && r.Key != wire.KeyISP && known(r.Key)
	}
	now = now || jump
	if w.open == nil {
		steady := jump && len(w.recent) >= 2 && w.jumped(b.T-wire.Slot)
		if v.place == "" && !steady {
			return nil, false
		}
		router, err := s.router(b.Router)
		if err != nil {
			return nil, false
		}
		w.open = &event{dev: w.dev, router: router, a: w.first(known, b.T, steady && v.place == ""), b: b.T + wire.Slot, game: b.Gamemode, place: v.place, down: v.down}
		if v.place == "" {
			w.open.place = placePing
		}
		started = true
	} else if now {
		w.open.b = b.T + wire.Slot
	} else if b.T-w.open.b >= calm-wire.Slot {
		e = w.open
		s.finish(w)
		return e, false
	}
	w.open.down = w.open.down || v.down
	w.open.game = w.open.game || b.Gamemode
	s.measure(w.open)
	s.write(w.open, true)
	return w.open, started
}

func (w *watcher) jumped(t int64) bool {
	for _, x := range w.recent {
		if x.T != t {
			continue
		}
		for _, r := range x.Rows {
			if u := w.usual[r.Key]; r.Key != wire.KeyRouter && r.Key != wire.KeyISP && r.Lost < r.Sent && (u == nil || r.Avg <= max(2.5*u.ping, u.ping+30)) {
				return false
			}
		}
		return true
	}
	return false
}

// first is the slot where the trouble began.
func (w *watcher) first(known func(string) bool, t int64, jump bool) int64 {
	if jump {
		return t - wire.Slot
	}
	for _, x := range w.recent {
		for _, r := range x.Rows {
			if r.Lost > 0 && r.Key != wire.KeyISP && known(r.Key) {
				return x.T
			}
		}
	}
	return t
}

func (s *store) finish(w *watcher) {
	s.measure(w.open)
	s.write(w.open, false)
	w.open = nil
}

// measure reads the whole event again and settles its place and numbers.
func (s *store) measure(e *event) {
	all, err := s.sums(e.dev, []int64{e.router}, e.a, e.b)
	if err != nil {
		log.Printf("event: %v", err)
		return
	}
	rows := map[string]*sum{}
	e.peak = 0
	for k, x := range all {
		rows[k] = &x
		if k != wire.KeyRouter && k != wire.KeyISP {
			e.peak = max(e.peak, x.Max)
		}
	}
	answered := func(k string) bool {
		if x := rows[k]; x != nil && x.Lost < x.Sent {
			return true
		}
		var n int
		s.db.QueryRow(`SELECT COUNT(*) FROM (SELECT 1 FROM fine JOIN target k ON k.n=tgt WHERE dev=? AND key=? AND lost<sent AND t>? LIMIT 1)`, e.dev, k, e.a-86400).Scan(&n)
		return n > 0
	}
	v := judge(rows, answered)
	e.loss = v.loss
	if v.place != "" {
		e.place = v.place
		return
	}
	if e.place != placePing && e.place != placeFull {
		if key, one := strings.CutPrefix(e.place, placeOne); one && !alone(rows, key, answered) {
			e.place = placeISP
		}
		return // the loss was real in its minute; keep the place found then
	}
	// Was the line busy with an upload at that moment? Any machine behind the same router
	// that counts its own traffic can tell.
	e.place, e.up = placePing, 0
	var full float64
	s.db.QueryRow(`SELECT COALESCE(MAX(tx),0)*8.0/?/1e6 FROM traffic WHERE t>=? AND t<? AND dev IN (SELECT n FROM device WHERE router=?)`, wire.Slot, e.a, e.b, e.router).Scan(&e.up)
	s.db.QueryRow(`SELECT up FROM speed WHERE router=? AND state='ok' AND t<? ORDER BY t DESC LIMIT 1`, e.router, e.b).Scan(&full)
	if full > 0 && e.up >= 0.7*full {
		e.place = placeFull
	}
}

func (s *store) write(e *event, open bool) {
	var err error
	if e.n == 0 {
		var r sql.Result
		if r, err = s.db.Exec(`INSERT INTO event(dev,router,place,down,a,b,open,loss,peak,up,game) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			e.dev, e.router, e.place, e.down, e.a, e.b, open, e.loss, e.peak, e.up, e.game); err == nil {
			e.n, err = r.LastInsertId()
		}
	} else {
		_, err = s.db.Exec(`UPDATE event SET place=?,down=?,a=?,b=?,open=?,loss=?,peak=?,up=?,game=? WHERE n=?`, e.place, e.down, e.a, e.b, open, e.loss, e.peak, e.up, e.game, e.n)
	}
	if err != nil {
		log.Printf("event: %v", err)
	}
}

// group joins what several devices behind one router saw at the same time into one event.
// Trouble between a device and the router is that device's own, so it stays apart.
type group struct {
	event
	devs []int64
	all  []event
	open bool
}

func (s *store) events(from, to int64) ([]group, error) {
	rows, err := s.db.Query(`SELECT n,dev,router,place,down,a,b,open,loss,peak,up,game FROM event WHERE b>? AND a<? ORDER BY a`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []group
	for rows.Next() {
		var e event
		var open bool
		if err := rows.Scan(&e.n, &e.dev, &e.router, &e.place, &e.down, &e.a, &e.b, &open, &e.loss, &e.peak, &e.up, &e.game); err != nil {
			return nil, err
		}
		joined := false
		for i := len(out) - 1; i >= 0 && !joined && e.place != placeLAN; i-- {
			g := &out[i]
			if g.router != e.router || !same(g.place, e.place) || e.a > g.b+30 || has(g.devs, e.dev) {
				continue
			}
			g.devs, g.all, joined = append(g.devs, e.dev), append(g.all, e), true
			g.b, g.open, g.down, g.game = max(g.b, e.b), g.open || open, g.down || e.down, g.game || e.game
			g.loss, g.peak, g.up = max(g.loss, e.loss), max(g.peak, e.peak), max(g.up, e.up)
			if e.place == placeFull {
				g.place = placeFull
			}
		}
		if !joined {
			out = append(out, group{event: e, devs: []int64{e.dev}, all: []event{e}, open: open})
		}
	}
	return out, rows.Err()
}

func same(a, b string) bool {
	jump := func(p string) bool { return p == placePing || p == placeFull }
	return a == b || jump(a) && jump(b)
}

func has(v []int64, x int64) bool {
	for _, y := range v {
		if x == y {
			return true
		}
	}
	return false
}

func (e *event) isJump() bool { return e.place == placePing || e.place == placeFull }

func (e *event) single() string { k, _ := strings.CutPrefix(e.place, placeOne); return k }
