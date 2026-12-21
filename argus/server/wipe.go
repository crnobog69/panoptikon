package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
)

// Everything measured. Devices, networks, targets and settings are not here, so clearing
// the measurements leaves them alone.
var measurements = []string{"fine", "minute", "jitter", "spread", "traffic", "traffic_minute", "trace", "speed"}

// wipeWish is a time between two moments; 0 leaves that side open.
type wipeWish struct{ From, To int64 }

func (p wipeWish) args() []any {
	if p.To == 0 {
		return []any{p.From, int64(1) << 60}
	}
	return []any{p.From, p.To}
}

func (p *wipeWish) check() error {
	if p.From < 0 || p.To < 0 || p.To != 0 && p.To <= p.From {
		return errors.New("почетак је после краја")
	}
	p.From -= p.From % 60 // most rows are whole minutes
	p.To -= p.To % 60
	if p.To != 0 && p.To == p.From {
		return errors.New("период је краћи од минута")
	}
	return nil
}

// apiData says what there is between two moments.
func (s *Server) apiData(r *http.Request) (any, error) {
	var p wipeWish
	if err := input(r, &p); err != nil {
		return nil, err
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	args := p.args()
	var first, last, events, speeds, pages, size int64
	err := errors.Join(
		s.st.db.QueryRow(`SELECT COALESCE(MIN(t),0),COALESCE(MAX(t)+60,0) FROM minute WHERE t>=? AND t<?`, args...).Scan(&first, &last),
		s.st.db.QueryRow(`SELECT COUNT(*) FROM event WHERE a>=? AND a<?`, args...).Scan(&events),
		s.st.db.QueryRow(`SELECT COUNT(*) FROM speed WHERE state<>'skip' AND t>=? AND t<?`, args...).Scan(&speeds),
		s.st.db.QueryRow(`PRAGMA page_count`).Scan(&pages),
		s.st.db.QueryRow(`PRAGMA page_size`).Scan(&size))
	if err != nil {
		return nil, err
	}
	return M{"first": first, "last": min(last, time.Now().Unix()), "events": events, "speeds": speeds, "size": pages * size}, nil
}

// apiWipe deletes the measurements between two moments, for good.
func (s *Server) apiWipe(r *http.Request) (any, error) {
	var p wipeWish
	if err := input(r, &p); err != nil {
		return nil, err
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	if err := s.wipe(p); err != nil {
		return nil, err
	}
	// gives the space back; the measurements are already gone, so a failure here is no reason to complain
	s.st.db.Exec(`VACUUM`)
	s.st.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return M{"ok": true}, nil
}

func (s *Server) wipe(p wipeWish) error {
	s.in.Lock()
	defer s.in.Unlock()
	args := p.args()
	tx, err := s.st.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range measurements {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE t>=? AND t<?`, args...); err != nil {
			return err
		}
	}
	for _, table := range []string{"event", "game"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE a>=? AND a<?`, args...); err != nil {
			return err
		}
	}
	now := time.Now().Unix()
	gone := span{a: p.From, b: p.To}
	if gone.b == 0 {
		gone.b = now
	}
	var list []span
	for _, x := range s.st.wiped() {
		if x.b > now-int64(keepFine/time.Second) { // older batches are refused anyway
			list = append(list, x)
		}
	}
	out := [][2]int64{}
	for _, x := range append(list, gone) {
		out = append(out, [2]int64{x.a, x.b})
	}
	text, _ := json.Marshal(out)
	if _, err := tx.Exec(`INSERT INTO kv VALUES('wiped',?) ON CONFLICT DO UPDATE SET v=excluded.v`, string(text)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// what was going on is read again from what is left; a new event may get the number of a
	// deleted one, so it must not count as already announced
	s.watch = map[int64]*watcher{}
	for dev := range s.told {
		if s.st.watcher(dev).open == nil {
			delete(s.told, dev)
		}
	}
	return nil
}

// wiped are the times that were cleared. A device that was offline then still holds its
// measurements and would bring them back.
func (s *store) wiped() (out []span) {
	var list [][2]int64
	json.Unmarshal([]byte(s.get("wiped")), &list)
	for _, x := range list {
		out = append(out, span{a: x[0], b: x[1]})
	}
	return out
}

func cleared(list []span, t int64) bool {
	return slices.ContainsFunc(list, func(x span) bool { return t >= x.a && t < x.b })
}
