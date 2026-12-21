package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"panoptikon/shared/wire"
)

// Every result is told, a test the user started louder than a planned one. Planned tests that
// fail again and again are told once per cooldown.
func TestSpeedTestIsTold(t *testing.T) {
	type message struct {
		Title, Message string
		Priority       int
	}
	got := make(chan message, 10)
	gotify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m message
		json.NewDecoder(r.Body).Decode(&m)
		got <- m
	}))
	defer gotify.Close()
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
	if err := cfg.save(`{"devices":{"nekron":{"name":"Некрон"}},"alerts":{"gotify_url":"`+gotify.URL+`"}}`, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, cfg: cfg, alerts: &alerter{dir: dir, cfg: cfg.current, sent: map[string]time.Time{}}}
	s.alerts.setToken("x")
	st.db.Exec(`INSERT INTO device(id,host,os,version,secret,link,ip,router,game,last) VALUES('nekron','','','','','','',1,0,0)`)
	d := s.devices()["nekron"]

	run := func(asked bool, fail string) {
		s.enqueue(d, asked)
		s.jobs[0].started = time.Now()
		s.speedDone(d.n, wire.Speed{ID: s.jobs[0].ticket, T: time.Now().Unix(), Down: 291.78, Up: 7.51, Ping: 8.56, Error: fail})
	}
	next := func(what string, want *message) {
		t.Helper()
		select {
		case m := <-got:
			if want == nil || m != *want {
				t.Errorf("%s: told %+v, want %+v", what, m, want)
			}
		case <-time.After(map[bool]time.Duration{true: 200 * time.Millisecond, false: 5 * time.Second}[want == nil]):
			if want != nil {
				t.Errorf("%s: nothing was told", what)
			}
		}
	}
	good := message{"Speedtest, Некрон", "Преузимање 292 Mbit/s\nСлање 7,5 Mbit/s\nПинг 8,6 ms", 5}
	run(true, "")
	next("asked", &good)
	run(true, "")
	next("asked again at once", &good)
	good.Priority = 2
	run(false, "")
	next("planned", &good)
	bad := message{"Speedtest није успео", "Некрон: нема везе", 3}
	run(false, "нема везе")
	next("planned, failed", &bad)
	run(false, "нема везе")
	next("planned, failed again", nil)
	run(true, "нема везе")
	next("asked, failed", &bad)

	s.enqueue(d, false)
	if s.enqueue(d, true); len(s.jobs) != 1 || !s.jobs[0].asked {
		t.Errorf("a planned test the user also asked for: %+v", s.jobs)
	}
}
