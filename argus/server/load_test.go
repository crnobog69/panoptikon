package server

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panoptikon/shared/wire"
)

// Loss while the line is full is told apart from loss while nobody uses it.
func TestLoad(t *testing.T) {
	st := testStore(t)
	cfg, err := openConfig(filepath.Join(t.TempDir(), "config.json"), "kosmar")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.save(`{"devices":{"kosmar":{},"nekron":{}},"targets":[{"name":"Cloudflare","ping":"1.1.1.1"}],"locations":{"bg":{"name":"Београд","routers":["`+mac+`"]}}}`, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, cfg: cfg, opt: Options{Data: t.TempDir()}}
	start := time.Date(2026, 12, 21, 10, 0, 0, 0, time.Local).Unix()
	mbit := func(v float64) uint64 { return uint64(v * 1e6 / 8 * wire.Slot) }
	kosmar, _ := st.device("kosmar")
	nekron, _ := st.device("nekron")
	// ten minutes; in the last three nekron downloads, and Kosmar loses packets in one slot of each
	for i := range int64(60) {
		for _, dev := range []int64{kosmar, nekron} {
			b := wire.Batch{T: start + i*wire.Slot, Router: mac, RX: mbit(2), TX: mbit(1), Rows: []wire.Row{{Key: wire.KeyRouter, Sent: 10, Min: 1, Avg: 1, Max: 1}, {Key: "1.1.1.1", Sent: 10, Min: 8, Avg: 8, Max: 9}}}
			if i >= 42 && dev == nekron {
				b.RX = mbit(280)
			}
			if i == 5 && dev == nekron {
				b.RX = mbit(900) // between two machines at home
			}
			if i >= 42 && i%6 == 0 && dev == kosmar {
				b.Rows[1].Lost = 2
			}
			if err := st.add(dev, b); err != nil {
				t.Fatal(err)
			}
		}
	}
	router, _ := st.router(mac)
	from, to := start+42*wire.Slot, start+60*wire.Slot
	st.db.Exec(`INSERT INTO event(dev,router,place,a,b,loss) VALUES(?,?,'isp',?,?,3)`, kosmar, router, from, to)
	ask := func() *extract {
		list, err := s.extracts(httptest.NewRequest("POST", "/", strings.NewReader(`{"from":"2026-12-21","to":"2026-12-21","location":"bg","where":"all"}`)))
		if err != nil {
			t.Fatal(err)
		}
		return list[0]
	}

	// without a Speedtest the traffic is known, but not whether the line was full
	x := ask()
	d, err := s.detail(x)
	if err != nil {
		t.Fatal(err)
	}
	if e := d.Events[0]; e.Full != nil || e.Moved == nil || *e.Moved != 280 || len(d.Loads) != 0 {
		t.Errorf("without a Speedtest: %+v, %+v", e, d.Loads)
	}

	st.db.Exec(`INSERT INTO speed(dev,router,t,state,down,up) VALUES(?,?,?,'ok',290,140)`, kosmar, router, start-86400)
	if d, err = s.detail(x); err != nil {
		t.Fatal(err)
	}
	if e := d.Events[0]; e.Full == nil || !*e.Full || *e.Moved != 280 || *e.Up != 1 {
		t.Errorf("a full line: %+v", e)
	}
	want := []detailLoad{{0, 30, 7, 840, 0, 0}, {30, 70, 0, 0, 0, 0}, {70, 100, 3, 360, 6, 1.6667}}
	if len(d.Loads) != 3 || d.Loads[0] != want[0] || d.Loads[1] != want[1] || d.Loads[2] != want[2] {
		t.Errorf("by load: %+v", d.Loads)
	}
	p, err := s.part(x)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, y := range p.Sections {
		switch y.Title {
		case "Периоди са губитком":
			for i, c := range y.Table.Columns {
				if strings.HasPrefix(c.Head, "Саобраћај") {
					found++
					if y.Table.Rows[0][i] != "280 / 1" || !y.Table.Bold(0, i) || !strings.Contains(y.Note, "веза је била пуна") {
						t.Errorf("traffic beside the loss: %v, %s", y.Table.Rows[0], y.Note)
					}
				}
			}
		case "Губитак по оптерећењу везе":
			found++
			if y.Table.Rows[2][3] != "6" || y.Table.Rows[1][1] != "–" {
				t.Errorf("by load: %v", y.Table.Rows)
			}
		}
	}
	if found != 2 {
		t.Errorf("%d of 2 places in the report", found)
	}

	// after a month only the minutes are left
	st.db.Exec(`DELETE FROM fine`)
	st.db.Exec(`DELETE FROM traffic`)
	if l, err := s.loadOf(x.events[0], s.st.capacity([]int64{router})); err != nil || !l.ok || l.down < 279 || l.down > 281 {
		t.Errorf("from minutes: %+v, %v", l, err)
	}
}
