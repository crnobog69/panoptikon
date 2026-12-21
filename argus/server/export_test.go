package server

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panoptikon/shared/wire"
)

// One export for all locations keeps them apart, and leaves out those nothing was measured at.
func TestExportEverywhere(t *testing.T) {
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
	if err := cfg.save(`{"devices":{"kosmar":{},"mlor":{}},"locations":{
		"bg":{"name":"Београд","routers":["02:00:00:00:00:01"],"isp":{"name":"Први","customer_number":"11-1"}},
		"km":{"name":"Митровица","routers":["02:00:00:00:00:02"],"isp":{"name":"Други","customer_number":"22-2"}},
		"prazno":{"name":"Празно","routers":["02:00:00:00:00:03"]}}}`, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, cfg: cfg, opt: Options{Data: dir}}
	now := time.Now()
	for id, mac := range map[string]string{"kosmar": "02:00:00:00:00:01", "mlor": "02:00:00:00:00:02", "": "02:00:00:00:00:03"} {
		if id == "" {
			st.router(mac)
			continue
		}
		n, err := st.device(id)
		if err != nil {
			t.Fatal(err)
		}
		at := now.Unix() - now.Unix()%wire.Slot
		if err := st.add(n, wire.Batch{T: at, Router: mac, Rows: []wire.Row{{Key: wire.KeyRouter, Sent: 10, Min: 1, Avg: 1, Max: 1}}}); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(place, date string) ([]*extract, error) {
		return s.extracts(httptest.NewRequest("POST", "/", strings.NewReader(`{"from":"`+date+`","to":"`+date+`","location":"`+place+`","where":"all","number":"typed"}`)))
	}
	today := now.Format("2006-01-02")
	all, err := ask(everywhere, today)
	if err != nil || len(all) != 2 || all[0].site.ID != "bg" || all[1].site.ID != "km" {
		t.Fatalf("%d locations, %v", len(all), err)
	}
	for i, id := range []string{"kosmar", "mlor"} {
		if len(all[i].devs) != 1 || all[i].devs[0].id != id {
			t.Errorf("%s: %+v", all[i].site.ID, all[i].devs)
		}
	}
	one, err := ask("km", today)
	if err != nil || len(one) != 1 {
		t.Fatalf("%d locations, %v", len(one), err)
	}
	if _, err := ask(everywhere, "2020-01-01"); err == nil {
		t.Error("an empty report was made")
	}
	for _, x := range []struct {
		list []*extract
		has  []string
		not  string
	}{{all, []string{`"locations"`, `"bg"`, `"km"`}, "prazno"}, {one, []string{`"location": "km"`}, `"bg"`}} {
		var b strings.Builder
		if err := s.writeJSON(x.list, &b); err != nil {
			t.Fatal(err)
		}
		for _, h := range x.has {
			if !strings.Contains(b.String(), h) {
				t.Errorf("no %s in %s", h, b.String())
			}
		}
		if strings.Contains(b.String(), x.not) {
			t.Errorf("%s in %s", x.not, b.String())
		}
		b.Reset()
		if err := s.writeCSV(x.list, &b); err != nil || strings.Count(b.String(), "\n") != 1+len(x.list) {
			t.Errorf("%v: %s", err, b.String())
		}
		b.Reset()
		if err := s.writePDF(x.list, &b); err != nil || !strings.HasPrefix(b.String(), "%PDF") {
			t.Errorf("pdf: %v", err)
		}
	}
}
