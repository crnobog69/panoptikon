package server

import (
	"path/filepath"
	"testing"
	"time"
)

// While somebody behind the router plays, a speed test whose time has come is left out for
// every device there, and a device somewhere else still has its own.
func TestNoSpeedTestDuringAGame(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	cfg, err := openConfig(filepath.Join(t.TempDir(), "config.json"), "kosmar")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.save(`{"devices":{"player":{},"home":{},"away":{}},"speedtest":{"together":{"every_hours":3,"start_at":"00:00"}}}`, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, cfg: cfg}
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	due := day.Add(now.Sub(day) / (3 * time.Hour) * (3 * time.Hour))
	add := func(id string, router int, game bool) {
		last := now
		if game { // then Iris reports once a minute, so its last word may be almost that old
			last = now.Add(-58 * time.Second)
		}
		if _, err := st.db.Exec(`INSERT INTO device(id,host,os,version,secret,link,ip,router,game,last) VALUES(?,?,'','','','','',?,?,?)`, id, id, router, game, last.Unix()); err != nil {
			t.Fatal(err)
		}
		st.put("speed:"+id, "1")
	}
	add("player", 1, true)
	add("home", 1, false)
	add("away", 2, false)
	s.plan(due.Add(time.Second))
	if len(s.jobs) != 1 || s.jobs[0].id != "away" {
		t.Errorf("queued %d tests", len(s.jobs))
	}
	var skipped int
	st.db.QueryRow(`SELECT COUNT(*) FROM speed WHERE state='skip' AND note='gamemode'`).Scan(&skipped)
	if skipped != 2 {
		t.Errorf("%d tests noted as left out, want 2", skipped)
	}
}
