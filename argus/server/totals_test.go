package server

import (
	"math"
	"path/filepath"
	"testing"

	"panoptikon/shared/wire"
)

// The report's totals: jitter is weighted by the number of pairs, a missing one does not
// count as zero, and minutes with a speed test behind the same router are left out.
func TestTotals(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	const start, mac = int64(1_800_000_000), "02:00:00:00:00:01"
	add := func(at int64, r wire.Row) {
		t.Helper()
		r.Key = "1.1.1.1"
		if err := st.add(1, wire.Batch{T: start + at, Router: mac, Rows: []wire.Row{r}}); err != nil {
			t.Fatal(err)
		}
	}
	add(0, wire.Row{Sent: 10, Min: 7, Avg: 8, Max: 9}) // an Iris that does not measure jitter yet
	add(60, wire.Row{Sent: 10, Lost: 1, Min: 7, Avg: 10, Max: 14, Jitter: 9, Pairs: 9})
	add(70, wire.Row{Sent: 10, Min: 7, Avg: 8, Max: 9, Jitter: 1, Pairs: 1})
	add(180, wire.Row{Sent: 10, Min: 90, Avg: 120, Max: 150, Jitter: 300, Pairs: 9}) // the line is full
	router, _ := st.router(mac)
	st.db.Exec(`INSERT INTO speed(dev,router,t,state) VALUES(1,?,?,'ok'),(1,?,?,'skip'),(1,99,?,'ok')`, router, start+185, router, start+65, start+5)

	all, err := st.totals(1, []int64{router}, start, start+3600)
	if err != nil {
		t.Fatal(err)
	}
	x := all["1.1.1.1"]
	if x.Sent != 30 || x.Lost != 1 || x.Max != 14 || math.Abs(x.Avg-(80+90+80)/29.0) > 1e-9 {
		t.Errorf("%+v", x)
	}
	if x.Pairs != 10 || x.Jitter != 1 || x.JFrom != start+60 || x.From != start || x.To != start+120 {
		t.Errorf("%+v", x)
	}
	if other, _ := st.totals(1, []int64{99}, start, start+3600); len(other) != 0 {
		t.Errorf("another router: %+v", other)
	}
}

func TestShareAndGrouped(t *testing.T) {
	for in, want := range map[float64]string{0: "0,00 %", 0.003: "< 0,01 %", 0.01: "0,01 %", 12.345: "12,35 %", 100: "100,00 %"} {
		if got := share(in); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1.000", 565130: "565.130", 1234567: "1.234.567"} {
		if got := grouped(in); got != want {
			t.Errorf("%d: %q, want %q", in, got, want)
		}
	}
}

// Every ping counts once, also when a minute arrives in pieces, and a minute with a speed test
// does not count at all.
func TestSpread(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	const start, mac = int64(1_800_000_000), "02:00:00:00:00:01"
	add := func(at int64, sent int, pings ...float64) {
		t.Helper()
		if err := st.add(1, wire.Batch{T: start + at, Router: mac, Rows: []wire.Row{{Key: "1.1.1.1", Sent: sent, Min: 1, Avg: 8, Max: 300, Pings: pings}}}); err != nil {
			t.Fatal(err)
		}
	}
	add(0, 10) // an Iris that does not send them yet
	for i := range int64(18) {
		p := []float64{8, 8, 8, 8, 8, 8, 8, 8, 8, 8}
		if i%6 == 0 {
			p[9] = 100
		}
		add(60+i*10, 10, p...)
	}
	add(240, 10, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200) // the line is full
	add(300, 2, 8, 8, 8)                                           // more came back than went out
	router, _ := st.router(mac)
	st.db.Exec(`INSERT INTO speed(dev,router,t,state) VALUES(1,?,?,'ok')`, router, start+241)

	all, err := st.totals(1, []int64{router}, start, start+3600)
	if err != nil {
		t.Fatal(err)
	}
	x := all["1.1.1.1"]
	if n := x.Spread.count(); n != 180 || x.SFrom != start+60 {
		t.Fatalf("%d pings, from %d", n, x.SFrom-start)
	}
	for share, want := range map[float64]float64{0.5: 8, 0.95: 8, 0.99: 100, 1: 100} {
		if got := x.Spread.under(share); math.Abs(got-want) > want*0.02 {
			t.Errorf("%v: %v, want %v", share, got, want)
		}
	}
	var h spread
	for _, ms := range []float64{math.NaN(), -1, 0, 0.04, 5000} {
		h.put(ms)
	}
	if h.count() != 3 || h[0] != 2 || h[255] != 1 {
		t.Errorf("%d counted", h.count())
	}
}

// A jump is seen per minute, says whether the way to the router already had it, and does not
// come from the provider's own address or from a speed test.
func TestJumps(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	const start, mac = int64(1_800_000_000), "02:00:00:00:00:01"
	for i, high := range [][3]float64{{1, 5, 9}, {1, 5, 120}, {90, 95, 130}, {1, 300, 9}, {1, 5, 140}} { // router, provider, internet
		var rows []wire.Row
		for k, key := range []string{wire.KeyRouter, wire.KeyISP, "1.1.1.1"} {
			rows = append(rows, wire.Row{Key: key, Sent: 10, Min: 1, Avg: []float64{1, 5, 9}[k], Max: high[k]})
		}
		if err := st.add(1, wire.Batch{T: start + int64(i)*60, Router: mac, Rows: rows}); err != nil {
			t.Fatal(err)
		}
	}
	router, _ := st.router(mac)
	st.db.Exec(`INSERT INTO speed(dev,router,t,state) VALUES(1,?,?,'ok')`, router, start+4*60+5)
	sums, err := st.totals(1, []int64{router}, start, start+3600)
	if err != nil {
		t.Fatal(err)
	}
	minutes, jumped, err := st.jumps(1, []int64{router}, start, start+3600, sums)
	if err != nil {
		t.Fatal(err)
	}
	if len(minutes) != 4 || len(jumped) != 2 {
		t.Fatalf("%d minutes, jumps %v", len(minutes), jumped)
	}
	if j, ok := jumped[start+60]; !ok || j.near || j.high != 120 || j.router != 1 {
		t.Error("the jump behind the router")
	}
	if j := jumped[start+120]; !j.near || j.router != 90 {
		t.Error("the jump on the way to the router")
	}
}
