package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panoptikon/shared/wire"
)

// A running test is followed only with the ticket it was started with, by a known Iris.
func TestSpeedLive(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	s := &Server{st: st}
	j := &job{dev: 7, ticket: "right", started: time.Now()}
	s.jobs = []*job{j}

	s.speedLive(7, "wrong", wire.Live{Phase: "down", Down: 1})
	s.speedLive(8, "right", wire.Live{Phase: "down", Down: 2})
	if j.live.Phase != "" {
		t.Errorf("took a word that was not meant for it: %+v", j.live)
	}
	s.speedLive(7, "right", wire.Live{ID: "right", Phase: "down", Down: 290, Downs: []float64{290}})
	if j.live.Down != 290 || j.live.ID != "" {
		t.Errorf("live is %+v", j.live)
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/iris/speed", strings.NewReader(`{"id":"right","phase":"up"}`))
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("x", 40))
	if s.irisSpeed(w, r); w.Code != http.StatusForbidden || j.live.Phase != "down" {
		t.Errorf("a stranger got %d, live is %+v", w.Code, j.live)
	}
}
