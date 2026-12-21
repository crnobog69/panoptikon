package server

import (
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"panoptikon/shared/wire"
)

// Demo writes a week of invented measurements into an empty folder. The events come out of
// the same detection the real ones do.
func Demo(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "argus.db")); err == nil {
		return errors.New(dir + " already holds a database")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	conf := strings.Replace(defaultConfig("kosmar"), `"kosmar": { "name": "", "color": "blue" }`, `"kosmar": { "name": "Кошмар", "color": "blue" },
    "nekron": { "name": "некрон", "color": "amber" },
    "laptop": { "name": "лаптоп", "color": "violet" }`, 1)
	conf = strings.Replace(conf, `"locations": {}`, `"locations": {
    "bg": {
      "name": "Бг",
      "routers": ["02:00:5e:10:00:01"],
      "isp": { "name": "Primer", "ping": "auto" }
    },
    "km": {
      "name": "Км",
      "routers": ["02:00:5e:20:00:01"],
      "isp": { "name": "auto", "ping": "auto" }
    }
  }`, 1)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(conf), 0o644); err != nil {
		return err
	}
	st, err := openStore(filepath.Join(dir, "argus.db"))
	if err != nil {
		return err
	}
	defer st.db.Close()
	st.db.Exec(`PRAGMA synchronous=OFF`)
	st.put("self", "kosmar")
	bg := wire.Net{Router: "02:00:5e:10:00:01", Gateway: "192.168.1.1", Link: "wired", ASN: "AS64496", Org: "Primer Net", Hop: "10.30.0.1"}
	km := wire.Net{Router: "02:00:5e:20:00:01", Gateway: "192.168.0.1", Link: "wifi", ASN: "AS64500", Org: "Drugi Net", Hop: "10.20.0.1"}
	now := time.Now().Truncate(wire.Slot * time.Second)
	at := func(daysAgo, h, m int) int64 {
		y, mo, d := now.Date()
		return time.Date(y, mo, d-daysAgo, h, m, 0, 0, now.Location()).Unix()
	}
	type trouble struct {
		a, b  int64
		place string
		loss  float64
		devs  string
		net   string
	}
	list := []trouble{{at(1, 21, 42), at(1, 21, 46), placeLAN, 0.06, "nekron", bg.Router}, {at(1, 21, 15), at(1, 21, 18), placeISP, 0.09, "laptop", km.Router}, {at(1, 20, 31), at(1, 20, 37), placeFull, 0, "", bg.Router},
		{at(2, 19, 48), at(2, 19, 52), placeISP, 0.07, "", bg.Router}, {at(3, 23, 12), at(3, 23, 20), placeISP, 0.03, "", bg.Router}, {at(4, 3, 10), at(4, 3, 16), placeISP, 1, "", bg.Router},
		{at(2, 17, 5), at(2, 17, 14), "load", 0.012, "", bg.Router}}
	for i, d := range []struct {
		id string
		on func(t time.Time) bool
	}{{"kosmar", func(time.Time) bool { return true }}, {"nekron", func(t time.Time) bool { return t.Hour() >= 16 }}, {"laptop", func(t time.Time) bool { return t.Hour() >= 18 && t.Hour() < 23 }}} {
		n, err := st.device(d.id)
		if err != nil {
			return err
		}
		w := st.watcher(n)
		tx := now.Add(-7 * 24 * time.Hour)
		for ; tx.Before(now); tx = tx.Add(wire.Slot * time.Second) {
			if !d.on(tx) {
				continue
			}
			net := bg
			if d.id == "laptop" && now.Sub(tx) < 60*time.Hour {
				net = km
			}
			t := tx.Unix()
			b := wire.Batch{T: t, Router: net.Router, RX: uint64(2e6 + rand.Float64()*6e6), TX: uint64(8e5 + rand.Float64()*2e6), Gamemode: d.id == "nekron" && tx.Hour() >= 20 && tx.Hour() < 22}
			base := []float64{0.55, 6.7, 8.2, 18}
			if net.Router == km.Router {
				base = []float64{2.3, 10.4, 15.1, 26.4}
			}
			for k, key := range []string{wire.KeyRouter, wire.KeyISP, "1.1.1.1", "146.66.155.66"} {
				p := base[k] + rand.Float64()*(0.1+base[k]*0.05)
				r := wire.Row{Key: key, Sent: 10, Min: p * 0.95, Avg: p, Max: p*1.1 + rand.Float64()}
				if rand.Float64() < 0.0004 {
					r.Lost = 1
				}
				for _, x := range list {
					if t < x.a || t >= x.b || x.net != net.Router || x.devs != "" && x.devs != d.id {
						continue
					}
					if x.place == placeFull && k > 0 {
						r.Avg += 60 + 30*math.Sin(float64(t-x.a)/60)
						r.Max = r.Avg + 8
						b.TX = uint64(37e6 / 8 * wire.Slot)
					}
					if x.place == "load" && d.id == "nekron" { // someone downloads as fast as the line goes
						b.RX = uint64(425e6 / 8 * wire.Slot)
					}
					if k > 0 || x.place == placeLAN {
						for range 10 {
							if rand.Float64() < x.loss && r.Lost < 10 {
								r.Lost++
							}
						}
						if x.loss == 1 {
							r.Lost, r.Min, r.Avg, r.Max = 10, 0, 0, 0
						}
					}
				}
				if r.Lost < r.Sent && now.Sub(tx) < 48*time.Hour { // measured only lately, as after an update
					r.Pairs = r.Sent - 1
					r.Jitter = float64(r.Pairs) * (0.1 + base[k]*0.03) * (0.6 + rand.Float64()*0.8)
					for range r.Sent - r.Lost {
						r.Pings = append(r.Pings, r.Min+(r.Max-r.Min)*math.Pow(rand.Float64(), 3))
					}
				}
				b.Rows = append(b.Rows, r)
			}
			if err := st.add(n, b); err != nil {
				return err
			}
			st.next(w, b, false)
		}
		net := bg
		if d.id == "laptop" {
			net = km
		}
		st.see(n, d.id, "linux/arm64", "v0.1.0", "100.101.102.10"+string(rune('3'+i)), net, false)
		router, _ := st.router(net.Router)
		for h := 3; h < 168; h += 3 {
			t := now.Add(-time.Duration(h) * time.Hour)
			if !d.on(t) {
				continue
			}
			state, note := "ok", ""
			if d.id == "nekron" && t.Hour() >= 20 && t.Hour() < 22 {
				state, note = "skip", "gamemode"
			}
			st.db.Exec(`INSERT INTO speed(dev,router,t,state,note,down,up,ping,ping_down,ping_up) VALUES(?,?,?,?,?,?,?,?,?,?)`, n, router, t.Unix(), state, note, 408+rand.Float64()*50, 38+rand.Float64()*2, 8, 55+rand.Float64()*9, 88+rand.Float64()*10)
		}
	}
	router, _ := st.router(bg.Router)
	st.db.Exec(`INSERT INTO trace(dev,router,t,tool,text) VALUES(1,?,?,'mtr',?)`, router, list[3].a+20, `HOST: kosmar                    Loss%   Snt   Last   Avg  Best  Wrst StDev
  1.|-- 192.168.1.1                0.0%    30    0.6   0.6   0.5   0.7   0.0
  2.|-- ???                      100.0%    30    0.0   0.0   0.0   0.0   0.0
  3.|-- 10.30.0.1                  6.7%    30    6.7   6.7   6.4   7.2   0.3
  4.|-- 10.30.0.46                 6.7%    30    6.6   6.8   6.5   7.3   0.3
  5.|-- 198.51.100.4               6.7%    30   10.6  17.6  10.6  44.7  15.1
  6.|-- 1.1.1.1                    6.7%    30    8.1   8.3   8.1   8.8   0.3`)
	return nil
}
