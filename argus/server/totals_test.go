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
