package server

import (
	"encoding/csv"
	"encoding/json"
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
		if err := s.writeCSV(x.list, &b); err != nil || strings.Count(b.String()[strings.Index(b.String(), "po minutima"):], "\n") != 2+len(x.list) {
			t.Errorf("%v: %s", err, b.String())
		}
		b.Reset()
		if err := s.writePDF(x.list, &b); err != nil || !strings.HasPrefix(b.String(), "%PDF") {
			t.Errorf("pdf: %v", err)
		}
	}
}

// The CSV and the JSON say what the PDF does: totals, jumps with their time, loss and Speedtest.
func TestExportDetail(t *testing.T) {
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
	const mac = "02:00:00:00:00:01"
	if err := cfg.save(`{"devices":{"kosmar":{},"nekron":{}},"targets":[{"name":"Cloudflare","ping":"1.1.1.1"}],"locations":{"bg":{"name":"Београд","routers":["`+mac+`"]}}}`, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, cfg: cfg, opt: Options{Data: dir}}
	start := time.Date(2026, 12, 21, 10, 0, 0, 0, time.Local).Unix()
	for _, id := range []string{"kosmar", "nekron"} {
		n, err := st.device(id)
		if err != nil {
			t.Fatal(err)
		}
		for i := range int64(5) {
			high := 9.0
			if i == 2 || i == 3 && id == "nekron" {
				high = 120
			}
			if err := st.add(n, wire.Batch{T: start + i*60, Router: mac, Rows: []wire.Row{{Key: wire.KeyRouter, Sent: 10, Min: 1, Avg: 1, Max: 2}, {Key: "1.1.1.1", Sent: 10, Lost: 1, Min: 8, Avg: 8, Max: high}}}); err != nil {
				t.Fatal(err)
			}
		}
		if id == "kosmar" {
			router, _ := st.router(mac)
			st.db.Exec(`INSERT INTO speed(dev,router,t,state,down,up,ping) VALUES(?,?,?,'ok',290,140,8)`, n, router, start+4*60+5)
			st.db.Exec(`INSERT INTO event(dev,router,place,a,b,loss,peak) VALUES(?,?,?,?,?,10,120)`, n, router, placeLAN, start+60, start+70)
			st.db.Exec(`INSERT INTO trace(dev,router,t,tool,text) VALUES(?,?,?,'mtr',?)`, n, router, start+75, "1. a\n2. b\n")
		}
	}
	list, err := s.extracts(httptest.NewRequest("POST", "/", strings.NewReader(`{"from":"2026-12-21","to":"2026-12-21","location":"bg","where":"all","mtr":true,"speedtest":true}`)))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := s.writeJSON(list, &b); err != nil {
		t.Fatal(err)
	}
	var d detail
	if err := json.Unmarshal([]byte(b.String()), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Devices) != 2 || len(d.Results) != 4 || len(d.Jumps) != 3 || len(d.Events) != 1 || len(d.Speeds) != 1 || len(d.Traces) != 1 {
		t.Fatalf("%s", b.String())
	}
	if j := d.Jumps[0]; j.Device != "kosmar" || j.Max != 120 || j.Router != 2 || j.Near || len(j.Also) != 1 || j.Also[0] != "nekron" {
		t.Errorf("a shared jump: %+v", j)
	}
	if j := d.Jumps[2]; j.Device != "nekron" || len(j.Also) != 0 {
		t.Errorf("a jump of one device: %+v", j)
	}
	if r := d.Results[1]; r.Sent != 40 || r.Lost != 4 || r.Loss != 10 || r.P95 != nil || *r.Max != 120 { // without the minute of the Speedtest
		t.Errorf("totals: %+v", r)
	}
	b.Reset()
	if err := s.writeCSV(list, &b); err != nil {
		t.Fatal(err)
	}
	tables := strings.Split(strings.TrimSpace(b.String()), "\n\n")
	want := map[string]int{"merenje": 2, "zbirni rezultati": 4, "skokovi pinga": 3, "periodi sa gubitkom": 2, "gubitak po opterecenju veze": 0, "speedtest": 1, "putanja paketa": 2, "po minutima": 20}
	if len(tables) != len(want) {
		t.Fatalf("%d tables in %s", len(tables), b.String())
	}
	for _, text := range tables {
		name, rest, _ := strings.Cut(text, "\n")
		rows, err := csv.NewReader(strings.NewReader(rest)).ReadAll() // it also checks that every row has as many fields as the head
		if err != nil || len(rows)-1 != want[name] {
			t.Errorf("%s: %d rows, %v", name, len(rows)-1, err)
		}
	}
	if !strings.Contains(b.String(), ",da\n") {
		t.Error("the minute of the Speedtest is not marked")
	}
	p, err := s.part(list[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range p.Sections {
		if x.Title == "Времена скокова" {
			if len(x.Table.Rows) != 2 || !x.Table.Bold(0, 1) || !x.Table.Bold(0, 2) || x.Table.Bold(1, 1) || !x.Table.Bold(1, 2) {
				t.Errorf("times of the jumps: %+v", x.Table.Rows)
			}
			return
		}
	}
	t.Error("no times of the jumps in the PDF")
}
