package server

import (
	"path/filepath"
	"testing"

	"panoptikon/shared/wire"
)

const mac = "02:00:5e:10:00:01"

func testStore(t *testing.T) *store {
	s, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	return s
}

// feed sends a quiet line with changes made by f, one batch per slot.
func feed(t *testing.T, s *store, w *watcher, from int64, slots int, f func(i int, b *wire.Batch)) {
	t.Helper()
	for i := range slots {
		b := wire.Batch{T: from + int64(i)*wire.Slot, Router: mac}
		for _, k := range []struct {
			key string
			ms  float64
		}{{wire.KeyRouter, 0.6}, {wire.KeyISP, 6.7}, {"1.1.1.1", 8.2}, {"146.66.155.66", 18}} {
			b.Rows = append(b.Rows, wire.Row{Key: k.key, Sent: 10, Min: k.ms, Avg: k.ms, Max: k.ms + 1})
		}
		if f != nil {
			f(i, &b)
		}
		if err := s.add(w.dev, b); err != nil {
			t.Fatal(err)
		}
		s.next(w, b, false)
	}
}

func lose(n int, rows ...int) func(int, *wire.Batch) {
	return func(_ int, b *wire.Batch) {
		for _, r := range rows {
			b.Rows[r].Lost = n
		}
	}
}

func TestEvents(t *testing.T) {
	const t0 = int64(1_797_800_000 / 60 * 60)
	for _, x := range []struct {
		name        string
		slots       int
		f           func(int, *wire.Batch)
		place       string
		down        bool
		loss        float64
		noEvent     bool
		wantSeconds int64
	}{
		{name: "provider", slots: 6, f: lose(1, 1, 2, 3), place: placeISP, loss: 10, wantSeconds: 60},
		{name: "cable to the router", slots: 6, f: lose(1, 0, 1, 2, 3), place: placeLAN, loss: 10, wantSeconds: 60},
		{name: "no internet", slots: 12, f: lose(10, 1, 2, 3), place: placeISP, down: true, loss: 100, wantSeconds: 120},
		{name: "one target", slots: 6, f: lose(2, 3), place: placeOne + "146.66.155.66", loss: 20, wantSeconds: 60},
		{name: "a little from every target", slots: 4, f: func(i int, b *wire.Batch) { b.Rows[[]int{3, 2, 1, 3}[i]].Lost = 1 }, place: placeISP, loss: 3.75, wantSeconds: 40},
		{name: "the provider's own address only", slots: 6, f: lose(5, 1), noEvent: true},
		{name: "a single lost packet", slots: 1, f: lose(1, 2), noEvent: true},
		{name: "high ping", slots: 6, f: func(_ int, b *wire.Batch) {
			for i := 1; i < 4; i++ {
				b.Rows[i].Avg, b.Rows[i].Max = 95, 103
			}
		}, place: placePing, wantSeconds: 60},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := testStore(t)
			dev, _ := s.device("kosmar")
			w := s.watcher(dev)
			feed(t, s, w, t0, 40, nil)
			feed(t, s, w, t0+400, x.slots, x.f)
			feed(t, s, w, t0+400+int64(x.slots)*10, 14, nil)
			got, err := s.events(t0, t0+10_000)
			if err != nil {
				t.Fatal(err)
			}
			if x.noEvent {
				if len(got) != 0 {
					t.Fatalf("unexpected %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("got %d events: %+v", len(got), got)
			}
			e := got[0]
			if e.place != x.place || e.down != x.down || e.open || e.a != t0+400 || e.b-e.a != x.wantSeconds || e.loss < x.loss-0.01 || e.loss > x.loss+0.01 {
				t.Fatalf("%+v", e)
			}
		})
	}
}

func TestTwoDevicesShareOneEvent(t *testing.T) {
	const t0 = int64(1_797_800_000 / 60 * 60)
	s := testStore(t)
	for _, id := range []string{"kosmar", "nekron"} {
		dev, _ := s.device(id)
		w := s.watcher(dev)
		feed(t, s, w, t0, 40, nil)
		feed(t, s, w, t0+400, 6, lose(1, 1, 2, 3))
		feed(t, s, w, t0+460, 14, nil)
		feed(t, s, w, t0+600, 6, lose(3, 0, 1, 2, 3))
		feed(t, s, w, t0+660, 14, nil)
	}
	got, _ := s.events(t0, t0+10_000)
	if len(got) != 3 || len(got[0].devs) != 2 || got[1].place != placeLAN || len(got[1].devs) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestEventSurvivesARestart(t *testing.T) {
	const t0 = int64(1_797_800_000 / 60 * 60)
	s := testStore(t)
	dev, _ := s.device("kosmar")
	feed(t, s, s.watcher(dev), t0, 40, nil)
	feed(t, s, s.watcher(dev), t0+400, 6, lose(2, 1, 2, 3))
	w := s.watcher(dev) // a new process
	if w.open == nil || w.usual["1.1.1.1"] == nil {
		t.Fatalf("%+v", w)
	}
	feed(t, s, w, t0+460, 14, nil)
	if got, _ := s.events(t0, t0+10_000); len(got) != 1 || got[0].open || got[0].b != t0+460 {
		t.Fatalf("%+v", got)
	}
}

func TestSpeedTestIsNotAnEvent(t *testing.T) {
	const t0 = int64(1_797_800_000 / 60 * 60)
	s := testStore(t)
	dev, _ := s.device("kosmar")
	w := s.watcher(dev)
	feed(t, s, w, t0, 40, nil)
	b := wire.Batch{T: t0 + 400, Router: mac, Rows: []wire.Row{{Key: "1.1.1.1", Sent: 10, Lost: 5, Avg: 100}, {Key: "146.66.155.66", Sent: 10, Lost: 5, Avg: 100}}}
	s.add(dev, b)
	if e, _ := s.next(w, b, true); e != nil {
		t.Fatalf("%+v", e)
	}
}

func TestBatchTwiceCountsOnce(t *testing.T) {
	s := testStore(t)
	dev, _ := s.device("kosmar")
	b := wire.Batch{T: 1_797_800_040, Router: mac, RX: 100, TX: 50, Rows: []wire.Row{{Key: "1.1.1.1", Sent: 10, Lost: 1, Min: 8, Avg: 9, Max: 10}}}
	if err := s.add(dev, b); err != nil {
		t.Fatal(err)
	}
	if err := s.add(dev, b); err != errOldBatch {
		t.Fatal(err)
	}
	b.T, b.Rows[0] = b.T+10, wire.Row{Key: "1.1.1.1", Sent: 10, Lost: 10}
	if err := s.add(dev, b); err != nil {
		t.Fatal(err)
	}
	var sent, lost, rx int
	var mn, av float64
	s.db.QueryRow(`SELECT sent,lost,mn,av FROM minute`).Scan(&sent, &lost, &mn, &av)
	s.db.QueryRow(`SELECT rx FROM traffic_minute`).Scan(&rx)
	if sent != 20 || lost != 11 || mn != 8 || av != 9 || rx != 200 {
		t.Fatal(sent, lost, mn, av, rx)
	}
}
