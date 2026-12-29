package server

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panoptikon/shared/wire"
)

func TestWipe(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(filepath.Join(dir, "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	cfg, err := openConfig(filepath.Join(dir, "config.json"), "kosmar")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, cfg: cfg, opt: Options{Data: dir}, watch: map[int64]*watcher{}, told: map[int64]string{}, want: map[int64]bool{}}
	const mac = "02:00:00:00:00:01"
	dev, err := st.device("kosmar")
	if err != nil {
		t.Fatal(err)
	}
	st.db.Exec(`UPDATE device SET secret='x' WHERE n=?`, dev)
	st.put("report:2026-12-21", "3")
	router, _ := st.router(mac)
	settings, _ := os.ReadFile(filepath.Join(dir, "config.json"))

	start := time.Now().Unix()/60*60 - 3600
	batch := func(at int64) wire.Batch {
		return wire.Batch{T: at, Router: mac, RX: 5, TX: 5, Gamemode: true, Rows: []wire.Row{{Key: "1.1.1.1", Sent: 10, Min: 8, Avg: 8, Max: 9, Jitter: 1, Pairs: 9, Pings: []float64{8, 8}}}}
	}
	for i := range int64(4) {
		at := start + i*600
		if err := st.add(dev, batch(at)); err != nil {
			t.Fatal(err)
		}
		st.db.Exec(`INSERT INTO speed(dev,router,t,state) VALUES(?,?,?,'ok')`, dev, router, at)
		st.db.Exec(`INSERT INTO trace(dev,router,t,tool,text) VALUES(?,?,?,'mtr','')`, dev, router, at)
		st.db.Exec(`INSERT INTO event(dev,router,place,a,b) VALUES(?,?,'isp',?,?)`, dev, router, at, at+60)
	}
	count := func(table string) (n int) {
		t.Helper()
		if err := st.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	do := func(body string) error {
		_, err := s.apiWipe(httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return err
	}
	all := append([]string{"event", "game"}, measurements...)

	for _, bad := range []string{`{"From":100,"To":50}`, `{"From":-5}`, `{"From":65,"To":70}`, `no`} {
		if do(bad) == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, x := range all {
		if n := count(x); n != 4 {
			t.Fatalf("%s: %d rows, want 4", x, n)
		}
	}

	// only the second of the four
	s.told[dev] = "4packet_loss"
	at := start + 600
	if err := do(fmt.Sprintf(`{"From":%d,"To":%d}`, at, at+60)); err != nil {
		t.Fatal(err)
	}
	for _, x := range all {
		if n := count(x); n != 3 {
			t.Errorf("%s: %d left, want 3", x, n)
		}
	}
	if len(s.told) != 0 {
		t.Error("a new event could pass for one already announced")
	}
	s.take(dev, "kosmar", batch(at)) // a device that was offline still had it
	s.take(dev, "kosmar", batch(at+120))
	if n := count("fine"); n != 4 {
		t.Errorf("%d rows, want 4: the deleted minute came back or the next one was refused", n)
	}

	if err := do(`{"From":0,"To":0}`); err != nil {
		t.Fatal(err)
	}
	for _, x := range all {
		if n := count(x); n != 0 {
			t.Errorf("%s: %d left", x, n)
		}
	}
	s.take(dev, "kosmar", batch(start))
	s.take(dev, "kosmar", batch(time.Now().Unix()/10*10+10))
	if n := count("fine"); n != 1 {
		t.Errorf("%d rows after clearing everything, want only the new one", n)
	}

	var secret string
	st.db.QueryRow(`SELECT secret FROM device WHERE id='kosmar'`).Scan(&secret)
	if now, _ := os.ReadFile(filepath.Join(dir, "config.json")); secret != "x" || count("router") != 1 || count("target") != 1 || st.get("report:2026-12-21") != "3" || string(now) != string(settings) {
		t.Error("something that is not a measurement was touched")
	}
}

// Whoever adds a table has to say whether clearing the measurements empties it.
func TestWipeKnowsEveryTable(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	known := " device router target enroll kv session power event game " + strings.Join(measurements, " ") + " "
	rows, err := st.db.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n); !strings.Contains(known, " "+n+" ") {
			t.Errorf("%s is in no list", n)
		}
	}
}
