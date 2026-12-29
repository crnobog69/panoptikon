package server

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"panoptikon/shared/wire"
)

// How long measurements are kept. Events, paths and speed tests are never deleted.
const (
	keepFine   = 30 * 24 * time.Hour  // ten-second rows
	keepMinute = 400 * 24 * time.Hour // one-minute rows
)

const schema = `
CREATE TABLE IF NOT EXISTS device(
	n INTEGER PRIMARY KEY, id TEXT UNIQUE NOT NULL, host TEXT NOT NULL DEFAULT '', os TEXT NOT NULL DEFAULT '',
	version TEXT NOT NULL DEFAULT '', secret TEXT NOT NULL DEFAULT '', link TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '',
	router INTEGER NOT NULL DEFAULT 0, game INTEGER NOT NULL DEFAULT 0, last INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS router(
	n INTEGER PRIMARY KEY, mac TEXT UNIQUE NOT NULL, gateway TEXT NOT NULL DEFAULT '', asn TEXT NOT NULL DEFAULT '',
	org TEXT NOT NULL DEFAULT '', hop TEXT NOT NULL DEFAULT '', first INTEGER NOT NULL, last INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS target(n INTEGER PRIMARY KEY, key TEXT UNIQUE NOT NULL);
CREATE TABLE IF NOT EXISTS fine(
	dev INTEGER, tgt INTEGER, t INTEGER, router INTEGER, sent INTEGER, lost INTEGER, mn REAL, av REAL, mx REAL,
	PRIMARY KEY(dev, tgt, t)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS minute(
	dev INTEGER, tgt INTEGER, t INTEGER, router INTEGER, sent INTEGER, lost INTEGER, mn REAL, av REAL, mx REAL, pk REAL,
	PRIMARY KEY(dev, tgt, t, router)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS jitter(dev INTEGER, tgt INTEGER, t INTEGER, router INTEGER, total REAL, pairs INTEGER, PRIMARY KEY(dev, tgt, t, router)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS spread(dev INTEGER, tgt INTEGER, t INTEGER, router INTEGER, counts BLOB, PRIMARY KEY(dev, tgt, t, router)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS traffic(dev INTEGER, t INTEGER, rx INTEGER, tx INTEGER, PRIMARY KEY(dev, t)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS traffic_minute(dev INTEGER, t INTEGER, rx INTEGER, tx INTEGER, rxmax INTEGER, txmax INTEGER, PRIMARY KEY(dev, t)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS game(n INTEGER PRIMARY KEY, dev INTEGER, a INTEGER, b INTEGER);
CREATE INDEX IF NOT EXISTS game_b ON game(b);
CREATE TABLE IF NOT EXISTS event(
	n INTEGER PRIMARY KEY, dev INTEGER, router INTEGER, place TEXT, down INTEGER NOT NULL DEFAULT 0,
	a INTEGER, b INTEGER, open INTEGER NOT NULL DEFAULT 0, loss REAL NOT NULL DEFAULT 0, peak REAL NOT NULL DEFAULT 0, up REAL NOT NULL DEFAULT 0,
	game INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS event_a ON event(a);
CREATE TABLE IF NOT EXISTS trace(n INTEGER PRIMARY KEY, dev INTEGER, router INTEGER, t INTEGER, tool TEXT, text TEXT, UNIQUE(dev, t));
CREATE TABLE IF NOT EXISTS speed(
	n INTEGER PRIMARY KEY, dev INTEGER, router INTEGER, t INTEGER, state TEXT, note TEXT NOT NULL DEFAULT '',
	down REAL NOT NULL DEFAULT 0, up REAL NOT NULL DEFAULT 0, ping REAL NOT NULL DEFAULT 0, ping_down REAL NOT NULL DEFAULT 0, ping_up REAL NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS speed_t ON speed(dev, t);
CREATE TABLE IF NOT EXISTS enroll(
	code TEXT PRIMARY KEY, name TEXT NOT NULL, created INTEGER NOT NULL, state TEXT NOT NULL,
	secret TEXT NOT NULL DEFAULT '', host TEXT NOT NULL DEFAULT '', os TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS session(token TEXT PRIMARY KEY, last INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS power(dev INTEGER PRIMARY KEY, mac TEXT NOT NULL, allowed INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS kv(k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

type store struct{ db *sql.DB }

func openStore(path string) (*store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(10000)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &store{db}, nil
}

func (s *store) get(k string) (v string) {
	s.db.QueryRow(`SELECT v FROM kv WHERE k=?`, k).Scan(&v)
	return v
}

func (s *store) put(k, v string) {
	s.db.Exec(`INSERT INTO kv VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
}

// row returns the number of a named thing, adding it when it is new.
func number(q interface {
	QueryRow(string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
}, find, add string, args ...any) (n int64, err error) {
	if err = q.QueryRow(find, args[0]).Scan(&n); err != sql.ErrNoRows {
		return n, err
	}
	r, err := q.Exec(add, args...)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (s *store) device(id string) (int64, error) {
	return number(s.db, `SELECT n FROM device WHERE id=?`, `INSERT INTO device(id) VALUES(?)`, id)
}

func (s *store) router(mac string) (int64, error) {
	now := time.Now().Unix()
	return number(s.db, `SELECT n FROM router WHERE mac=?`, `INSERT INTO router(mac,first,last) VALUES(?,?,?)`, mac, now, now)
}

func (s *store) target(key string) (int64, error) {
	return number(s.db, `SELECT n FROM target WHERE key=?`, `INSERT INTO target(key) VALUES(?)`, key)
}

// see remembers what a machine said about itself and its network.
func (s *store) see(dev int64, host, os, version, ip string, n wire.Net, game bool) error {
	var router int64
	if n.Router != "" {
		var err error
		if router, err = s.router(n.Router); err != nil {
			return err
		}
		if _, err = s.db.Exec(`UPDATE router SET last=?, gateway=?, asn=CASE WHEN ?='' THEN asn ELSE ? END, org=CASE WHEN ?='' THEN org ELSE ? END, hop=CASE WHEN ?='' THEN hop ELSE ? END WHERE n=?`,
			time.Now().Unix(), n.Gateway, n.ASN, n.ASN, n.Org, n.Org, n.Hop, n.Hop, router); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(`UPDATE device SET host=?, os=?, version=?, ip=?, link=?, router=CASE WHEN ?=0 THEN router ELSE ? END, game=?, last=? WHERE n=?`,
		host, os, version, ip, n.Link, router, router, game, time.Now().Unix(), dev)
	return err
}

var errOldBatch = errors.New("already stored")

// add stores one batch. The same batch may arrive twice when an answer got lost on the way.
func (s *store) add(dev int64, b wire.Batch) error {
	if b.T%wire.Slot != 0 || b.Router == "" || len(b.Rows) == 0 || len(b.Rows) > 16 {
		return errors.New("неисправан запис")
	}
	router, err := s.router(b.Router)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	minute, fresh := b.T-b.T%60, false
	for _, r := range b.Rows {
		if r.Sent <= 0 || r.Lost < 0 || r.Lost > r.Sent {
			continue
		}
		tgt, err := number(tx, `SELECT n FROM target WHERE key=?`, `INSERT INTO target(key) VALUES(?)`, r.Key)
		if err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT OR IGNORE INTO fine VALUES(?,?,?,?,?,?,?,?,?)`, dev, tgt, b.T, router, r.Sent, r.Lost, r.Min, r.Avg, r.Max)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		fresh = true
		if _, err := tx.Exec(`INSERT INTO minute VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO UPDATE SET
			mn = CASE WHEN sent=lost THEN excluded.mn WHEN excluded.sent=excluded.lost THEN mn ELSE min(mn, excluded.mn) END,
			av = CASE WHEN sent+excluded.sent=lost+excluded.lost THEN 0 ELSE (av*(sent-lost) + excluded.av*(excluded.sent-excluded.lost)) / (sent-lost+excluded.sent-excluded.lost) END,
			mx = max(mx, excluded.mx), pk = max(pk, excluded.pk), sent = sent+excluded.sent, lost = lost+excluded.lost`,
			dev, tgt, minute, router, r.Sent, r.Lost, r.Min, r.Avg, r.Max, r.Avg); err != nil {
			return err
		}
		if r.Pairs > 0 && r.Pairs <= r.Sent && r.Jitter >= 0 {
			if _, err := tx.Exec(`INSERT INTO jitter VALUES(?,?,?,?,?,?) ON CONFLICT DO UPDATE SET total=total+excluded.total, pairs=pairs+excluded.pairs`, dev, tgt, minute, router, r.Jitter, r.Pairs); err != nil {
				return err
			}
		}
		if n := len(r.Pings); n > 0 && n <= r.Sent-r.Lost {
			if err := spreadOut(tx, dev, tgt, minute, router, r.Pings); err != nil {
				return err
			}
		}
	}
	if !fresh {
		return errOldBatch
	}
	if b.RX+b.TX > 0 {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO traffic VALUES(?,?,?,?)`, dev, b.T, b.RX, b.TX); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO traffic_minute VALUES(?,?,?,?,?,?) ON CONFLICT DO UPDATE SET rx=rx+excluded.rx, tx=tx+excluded.tx, rxmax=max(rxmax,excluded.rxmax), txmax=max(txmax,excluded.txmax)`,
			dev, minute, b.RX, b.TX, b.RX, b.TX); err != nil {
			return err
		}
	}
	if b.Gamemode {
		r, err := tx.Exec(`UPDATE game SET b=max(b,?) WHERE dev=? AND b>=? AND a<=?`, b.T+wire.Slot, dev, b.T-60, b.T)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			if _, err := tx.Exec(`INSERT INTO game(dev,a,b) VALUES(?,?,?)`, dev, b.T, b.T+wire.Slot); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *store) clean() {
	now := time.Now()
	for _, q := range []struct {
		table string
		keep  time.Duration
	}{{"fine", keepFine}, {"traffic", keepFine}, {"minute", keepMinute}, {"jitter", keepMinute}, {"spread", keepMinute}, {"traffic_minute", keepMinute}} {
		s.db.Exec(`DELETE FROM `+q.table+` WHERE t < ?`, now.Add(-q.keep).Unix())
	}
	s.db.Exec(`DELETE FROM enroll WHERE created < ? AND state <> 'waiting'`, now.Add(-24*time.Hour).Unix())
}

// point is one place on a chart; ok is false where nothing was measured.
type point struct {
	Ping, Loss float64
	ok         bool
}

// sum is a target over a period.
type sum struct {
	Sent, Lost    int
	Avg, Max, Top float64 // Top is the highest ten-second average
}

func (x sum) loss() float64 {
	if x.Sent == 0 {
		return 0
	}
	return 100 * float64(x.Lost) / float64(x.Sent)
}

func in(routers []int64) string {
	if len(routers) == 0 {
		return "(-1)"
	}
	return "(" + strings.Trim(strings.ReplaceAll(fmt.Sprint(routers), " ", ","), "[]") + ")"
}

// source picks ten-second rows for short periods and minutes for long or old ones.
func source(from, step int64) (table, peak string) {
	if step >= 300 || from < time.Now().Add(-keepFine).Unix() {
		return "minute", "pk"
	}
	return "fine", "av"
}

// series cuts [from, from+n*step) into n points. A short jump inside a wide point is shown at
// its height instead of being averaged away.
func (s *store) series(dev, tgt int64, routers []int64, from, step int64, n int) ([]point, error) {
	table, peak := source(from, step)
	rows, err := s.db.Query(`SELECT (t-?)/?, SUM(sent), SUM(lost), SUM(av*(sent-lost)), MAX(`+peak+`) FROM `+table+`
		WHERE dev=? AND tgt=? AND t>=? AND t<? AND router IN `+in(routers)+` GROUP BY 1`, from, step, dev, tgt, from, from+step*int64(n))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]point, n)
	for rows.Next() {
		var i, sent, lost int
		var total, top float64
		if err := rows.Scan(&i, &sent, &lost, &total, &top); err != nil {
			return nil, err
		}
		p := point{ok: true, Loss: 100 * float64(lost) / float64(sent)}
		if sent > lost {
			if p.Ping = total / float64(sent-lost); top > p.Ping*1.5+5 {
				p.Ping = top
			}
		}
		out[i] = p
	}
	return out, rows.Err()
}

// sums adds up every target of a device over a period, by target key.
func (s *store) sums(dev int64, routers []int64, from, to int64) (map[string]sum, error) {
	table, peak := source(from, (to-from)/200)
	rows, err := s.db.Query(`SELECT k.key, SUM(sent), SUM(lost), COALESCE(SUM(av*(sent-lost))/NULLIF(SUM(sent-lost),0),0), MAX(mx), MAX(`+peak+`)
		FROM `+table+` JOIN target k ON k.n=tgt WHERE dev=? AND t>=? AND t<? AND router IN `+in(routers)+` GROUP BY tgt`, dev, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]sum{}
	for rows.Next() {
		var k string
		var x sum
		if err := rows.Scan(&k, &x.Sent, &x.Lost, &x.Avg, &x.Max, &x.Top); err != nil {
			return nil, err
		}
		out[k] = x
	}
	return out, rows.Err()
}

// total is everything measured towards one target, the minutes with a speed test left out:
// it fills the line, so those pings say nothing about the provider.
type total struct {
	Sent, Lost, Pairs int
	Avg, Max, Jitter  float64
	Spread            spread
	From, To          int64 // the first minute, the end of the last
	JFrom, SFrom      int64 // the first minute with jitter, and with the spread
}

func (x total) loss() float64 { return sum{Sent: x.Sent, Lost: x.Lost}.loss() }

// measured picks the minutes of one device behind the given routers, leaving out those in which
// a speed test was filling the line.
func measured(table string, routers []int64) string {
	busy := ` FROM speed WHERE state<>'skip' AND router IN ` + in(routers)
	return ` FROM ` + table + ` JOIN target k ON k.n=tgt WHERE dev=? AND t>=? AND t<? AND router IN ` + in(routers) + ` AND t NOT IN (
		SELECT t-t%60` + busy + ` UNION SELECT t+40-(t+40)%60` + busy + `)`
}

func (s *store) totals(dev int64, routers []int64, from, to int64) (map[string]total, error) {
	where := func(table string) string { return measured(table, routers) + ` GROUP BY tgt` }
	out := map[string]total{}
	rows, err := s.db.Query(`SELECT k.key, SUM(sent), SUM(lost), COALESCE(SUM(av*(sent-lost))/NULLIF(SUM(sent-lost),0),0), MAX(mx), MIN(t), MAX(t)+60`+where("minute"), dev, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var x total
		if err := rows.Scan(&k, &x.Sent, &x.Lost, &x.Avg, &x.Max, &x.From, &x.To); err != nil {
			return nil, err
		}
		out[k] = x
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.Query(`SELECT k.key, SUM(total)/SUM(pairs), SUM(pairs), MIN(t)`+where("jitter"), dev, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var j float64
		var n int
		var first int64
		if err := rows.Scan(&k, &j, &n, &first); err != nil {
			return nil, err
		}
		if x, ok := out[k]; ok {
			x.Jitter, x.Pairs, x.JFrom = j, n, first
			out[k] = x
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.Query(`SELECT k.key, t, counts`+measured("spread", routers), dev, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := map[string]*total{}
	for rows.Next() {
		var k string
		var t int64
		var b []byte
		if err := rows.Scan(&k, &t, &b); err != nil {
			return nil, err
		}
		x := all[k]
		if x == nil {
			y, ok := out[k]
			if !ok {
				continue
			}
			x = &y
			all[k] = x
		}
		x.Spread.unpack(b)
		if x.SFrom == 0 || t < x.SFrom {
			x.SFrom = t
		}
	}
	for k, x := range all {
		out[k] = *x
	}
	return out, rows.Err()
}

// leastSpread is how many pings P95 and P99 need: the 99th of fewer than a hundred means nothing.
const leastSpread = 100

// jump is the highest ping of a minute in which it jumped, and what it was to the router then.
type jump struct {
	high, router float64
	near         bool // it jumped already on the way to the router
}

const jumpBy = 50 // ms over the average; what a player notices

// jumps are the minutes in which one device saw the ping to something on the internet jump, and
// whether it jumped already on the way to the router. highs are the highest pings of all the minutes.
func (s *store) jumps(dev int64, routers []int64, from, to int64, sums map[string]total) (highs map[int64]float64, jumped map[int64]jump, err error) {
	rows, err := s.db.Query(`SELECT k.key, t, mx`+measured("minute", routers), dev, from, to)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	highs, jumped = map[int64]float64{}, map[int64]jump{}
	near := map[int64]jump{}
	for rows.Next() {
		var k string
		var t int64
		var high float64
		if err := rows.Scan(&k, &t, &high); err != nil {
			return nil, nil, err
		}
		over := high >= sums[k].Avg+jumpBy
		switch {
		case k == wire.KeyRouter:
			near[t] = jump{router: high, near: over}
		case k != wire.KeyISP: // the provider's own address may answer late when it has more important work
			highs[t] = max(highs[t], high)
			if over {
				jumped[t] = jump{high: max(jumped[t].high, high)}
			}
		}
	}
	for t, j := range jumped {
		jumped[t] = jump{high: j.high, router: near[t].router, near: near[t].near}
	}
	return highs, jumped, rows.Err()
}
