package server

import (
	"fmt"

	"panoptikon/argus/report"
	"panoptikon/shared/wire"
)

// fullLine is the part of the best Speedtest from which the line counts as full. A full line
// drops packets by itself, so loss then says little about the provider.
const fullLine = 0.7

// capacity is the best Speedtest behind a router, in Mbit/s; 0 when there is none.
type capacity struct{ down, up float64 }

func (s *store) capacity(routers []int64) (c capacity) {
	s.db.QueryRow(`SELECT COALESCE(MAX(down),0), COALESCE(MAX(up),0) FROM speed WHERE state='ok' AND router IN `+in(routers)).Scan(&c.down, &c.up)
	return c
}

func (c capacity) known() bool { return c.down > 0 && c.up > 0 }

// load is the traffic of the busiest device behind a router, in Mbit/s.
type load struct {
	down, up float64
	ok       bool // someone counted it
}

// add takes the bytes one device moved in a slot. More than the line can carry went between
// the machines at home and never reached it.
func (l *load) add(rx, tx int64, c capacity) {
	const mbit = 8.0 / wire.Slot / 1e6
	down, up := float64(rx)*mbit, float64(tx)*mbit
	if c.known() && down > 1.25*c.down {
		down = 0
	}
	if c.known() && up > 1.25*c.up {
		up = 0
	}
	l.down, l.up, l.ok = max(l.down, down), max(l.up, up), true
}

// share is how full the line was, from 0 to about 1.
func (l load) share(c capacity) float64 {
	if !l.ok || !c.known() {
		return 0
	}
	return max(l.down/c.down, l.up/c.up)
}

func (l load) full(c capacity) bool { return l.share(c) >= fullLine }

// loadDuring is the traffic while packets were being lost between a and b: the average of the
// slots with a loss, or of all of them when only the ping was high. devs are everyone who
// measured behind the router, losers those who saw the event.
func (s *store) loadDuring(routers, devs, losers []int64, a, b int64, c capacity) (l load, err error) {
	for _, x := range []struct{ loss, traffic, columns string }{{"fine", "traffic", "rx,tx"}, {"minute", "traffic_minute", "rxmax,txmax"}} {
		if x.loss == "minute" { // the ten-second rows are gone after a month
			a -= a % 60
		}
		slots := map[int64]*load{}
		rows, err := s.db.Query(`SELECT t,`+x.columns+` FROM `+x.traffic+` WHERE t>=? AND t<? AND dev IN `+in(devs), a, b)
		if err != nil {
			return l, err
		}
		for rows.Next() {
			var t, rx, tx int64
			if err = rows.Scan(&t, &rx, &tx); err != nil {
				break
			}
			if slots[t] == nil {
				slots[t] = &load{}
			}
			slots[t].add(rx, tx, c)
		}
		rows.Close()
		if err != nil {
			return l, err
		}
		if len(slots) == 0 {
			continue
		}
		lossy := map[int64]*load{}
		if rows, err = s.db.Query(`SELECT DISTINCT t FROM `+x.loss+` WHERE lost>0 AND t>=? AND t<? AND dev IN `+in(losers)+` AND router IN `+in(routers), a, b); err != nil {
			return l, err
		}
		for rows.Next() {
			var t int64
			if err = rows.Scan(&t); err != nil {
				break
			}
			if y := slots[t]; y != nil {
				lossy[t] = y
			}
		}
		rows.Close()
		if err != nil {
			return l, err
		}
		if len(lossy) > 0 {
			slots = lossy
		}
		for _, y := range slots {
			l.down, l.up, l.ok = l.down+y.down/float64(len(slots)), l.up+y.up/float64(len(slots)), true
		}
		return l, nil
	}
	return l, nil
}

func (s *Server) loadOf(g group, c capacity) (load, error) {
	devs := []int64{}
	for _, d := range s.present([]int64{g.router}, g.a, g.b) {
		devs = append(devs, d.n)
	}
	return s.st.loadDuring([]int64{g.router}, devs, g.devs, g.a, g.b, c)
}

// loadLoss is what was lost while the line was this busy.
type loadLoss struct {
	from, to   float64 // part of the best Speedtest
	minutes    int
	sent, lost int
}

// lossByLoad splits the pings to the internet by how busy the line was in their minute. It is
// empty without a Speedtest, because then nobody knows what the line can carry.
func (s *Server) lossByLoad(x *extract, c capacity) ([]loadLoss, error) {
	if !c.known() {
		return nil, nil
	}
	ids := []int64{}
	for _, d := range x.devs {
		ids = append(ids, d.n)
	}
	routers, busy := x.site.numbers(), map[int64]*load{}
	// a laptop counts only in the minutes it spent behind this router
	rows, err := s.st.db.Query(`SELECT q.t,q.rxmax,q.txmax FROM traffic_minute q JOIN minute m ON m.dev=q.dev AND m.t=q.t AND m.tgt=(SELECT n FROM target WHERE key='`+wire.KeyRouter+`') AND m.router IN `+in(routers)+`
		WHERE q.dev IN `+in(ids)+` AND q.t>=? AND q.t<?`, x.from.Unix(), x.end())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t, rx, tx int64
		if err := rows.Scan(&t, &rx, &tx); err != nil {
			return nil, err
		}
		if busy[t] == nil {
			busy[t] = &load{}
		}
		busy[t].add(rx, tx, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []loadLoss{{from: 0, to: 0.3}, {from: 0.3, to: fullLine}, {from: fullLine, to: 1}}
	seen := map[int64]bool{}
	for _, id := range ids {
		rows, err := s.st.db.Query(`SELECT t, SUM(sent), SUM(lost)`+measured("minute", routers)+` AND k.key NOT IN ('`+wire.KeyRouter+`','`+wire.KeyISP+`') GROUP BY t`, id, x.from.Unix(), x.end())
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var t int64
			var sent, lost int
			if err := rows.Scan(&t, &sent, &lost); err != nil {
				return nil, err
			}
			l := busy[t]
			if l == nil {
				continue
			}
			k, share := 0, l.share(c)
			for k < len(out)-1 && share >= out[k].to {
				k++
			}
			if !seen[t] {
				seen[t] = true
				out[k].minutes++
			}
			out[k].sent, out[k].lost = out[k].sent+sent, out[k].lost+lost
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	return out, nil
}

func (l loadLoss) loss() float64 { return 100 * float64(l.lost) / float64(max(l.sent, 1)) }

func loadTable(list []loadLoss, c capacity) report.Section {
	number := func(head string, width float64) report.Column {
		return report.Column{Head: head, Width: width, Right: true, Mono: true}
	}
	t := report.Table{Columns: []report.Column{{Head: "Оптерећење везе", Width: 40}, {Head: "Мерено", Width: 30, Right: true}, number("Послато", 30), number("Изгубљено", 30), number("Губитак", 30)}}
	for i, l := range list {
		name := fmt.Sprintf("од %.0f до %.0f %%", 100*l.from, 100*l.to)
		switch i {
		case 0:
			name = fmt.Sprintf("испод %.0f %%", 100*l.to)
		case len(list) - 1:
			name = fmt.Sprintf("%.0f %% и више", 100*l.from)
		}
		row := []string{name, "–", "–", "–", "–"}
		if l.minutes > 0 {
			row = []string{name, duration(int64(l.minutes) * 60), grouped(l.sent), grouped(l.lost), share(l.loss())}
		}
		t.Rows = append(t.Rows, row)
	}
	return report.Section{Title: "Губитак по оптерећењу везе", Table: t, Note: fmt.Sprintf("Пингови свих уређаја ка циљевима на интернету. 100 %% је најбољи Speedtest: преузимање %.0f, слање %.0f Mbit/s. Рачуна се уређај са највећим саобраћајем у том минуту. Кад је веза пуна, део губитка је уобичајен.", c.down, c.up)}
}
