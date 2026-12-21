package server

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"panoptikon/argus/report"
	"panoptikon/shared/wire"
)

// seen is what one device measured at a location in the asked period.
type seen struct {
	deviceInfo
	sums     map[string]total
	from, to int64
	seconds  int               // one ping a second, so the pings to one target are also the seconds
	highs    map[int64]float64 // the highest ping of each minute
	jumps    map[int64]jump
}

func (s *Server) seen(x *extract) ([]seen, error) {
	var out []seen
	for _, d := range x.devs {
		one := seen{deviceInfo: d}
		var err error
		if one.sums, err = s.st.totals(d.n, x.site.numbers(), x.from.Unix(), x.end()); err != nil {
			return nil, err
		}
		for _, k := range x.keys {
			if y, ok := one.sums[k]; ok {
				one.from, one.to, one.seconds = earlier(one.from, y.From), max(one.to, y.To), max(one.seconds, y.Sent)
			}
		}
		if one.seconds == 0 {
			continue
		}
		one.to = min(one.to, time.Now().Unix())
		if one.highs, one.jumps, err = s.st.jumps(d.n, x.site.numbers(), x.from.Unix(), x.end(), one.sums); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// jumpMinutes are the minutes in which the ping of any device jumped, in order.
func jumpMinutes(list []seen) []int64 {
	all := map[int64]bool{}
	for _, d := range list {
		for t := range d.jumps {
			all[t] = true
		}
	}
	return slices.Sorted(maps.Keys(all))
}

const mostJumps = 20 // in the PDF; the other formats have all of them

// jumpTimes puts the devices next to each other in the minutes with a jump, so that it shows
// whether they had it at the same time.
func jumpTimes(list []seen) (report.Section, bool) {
	times := jumpMinutes(list)
	if len(times) == 0 {
		return report.Section{}, false
	}
	list = slices.DeleteFunc(slices.Clone(list), func(d seen) bool { return len(list) > 6 && len(d.jumps) == 0 })
	list = list[:min(len(list), 6)]
	high := func(t int64) (v float64) {
		for _, d := range list {
			if j, ok := d.jumps[t]; ok {
				v = max(v, j.high)
			}
		}
		return v
	}
	note := "Највиши пинг у том минуту, ms. Подебљано: скок. До рутера: највиши пинг до рутера на уређајима са скоком."
	if n := len(times); n > mostJumps {
		slices.SortStableFunc(times, func(a, b int64) int { return int(high(b)*10) - int(high(a)*10) })
		times = times[:mostJumps]
		slices.Sort(times)
		note = "Наведено је " + strconv.Itoa(mostJumps) + " највиших од укупно " + grouped(n) + ". " + note
	}
	t := report.Table{Columns: []report.Column{{Head: "Време", Width: 34, Mono: true}}}
	for _, d := range list {
		t.Columns = append(t.Columns, report.Column{Head: d.id, Width: 22, Right: true, Mono: true})
	}
	t.Columns = append(t.Columns, report.Column{Head: "До рутера", Width: 22, Right: true, Mono: true})
	bold := map[[2]int]bool{}
	for i, m := range times {
		row, router := []string{time.Unix(m, 0).Format(day + " 15:04")}, 0.0
		for k, d := range list {
			text := "–"
			if v, ok := d.highs[m]; ok {
				text = decimal(v, 1)
			}
			if j, ok := d.jumps[m]; ok {
				bold[[2]int{i, k + 1}], router = true, max(router, j.router)
			}
			row = append(row, text)
		}
		t.Rows = append(t.Rows, append(row, decimal(router, 1)))
	}
	t.Bold = func(i, j int) bool { return bold[[2]int{i, j}] }
	return report.Section{Title: "Времена скокова", Table: t, Note: note}, true
}

// detail is everything the PDF says about one location, as data. The JSON is this, and the
// CSV is its tables one after another.
type detail struct {
	Location string        `json:"location"`
	Name     string        `json:"name"`
	ISP      string        `json:"isp"`
	ASN      string        `json:"asn"`
	From     string        `json:"from"`
	To       string        `json:"to"`
	Devices  []detailDev   `json:"devices"`
	Targets  []detailAim   `json:"targets"`
	Results  []detailSum   `json:"results"`
	Jumps    []detailJump  `json:"ping_jumps"`
	Events   []detailEvent `json:"events"`
	Loads    []detailLoad  `json:"loss_by_load,omitempty"`
	Speeds   []detailSpeed `json:"speedtests,omitempty"`
	Traces   []detailTrace `json:"traces,omitempty"`
}

type detailDev struct {
	Device  string `json:"device"`
	Link    string `json:"link"`
	From    string `json:"measured_from"`
	To      string `json:"measured_to"`
	Seconds int    `json:"measured_seconds"`
	Minutes int    `json:"minutes"`
	Jumps   int    `json:"minutes_with_jump"`
}

type detailAim struct {
	Target  string `json:"target"`
	Address string `json:"address"`
}

// a value that was not measured is null, never 0
type detailSum struct {
	Device string   `json:"device"`
	Target string   `json:"target"`
	Sent   int      `json:"sent"`
	Lost   int      `json:"lost"`
	Loss   float64  `json:"loss_percent"`
	Avg    *float64 `json:"avg_ms"`
	P95    *float64 `json:"p95_ms"`
	P99    *float64 `json:"p99_ms"`
	Max    *float64 `json:"max_ms"`
	Jitter *float64 `json:"jitter_ms"`
}

type detailJump struct {
	Time   string   `json:"time"`
	Device string   `json:"device"`
	Max    float64  `json:"max_ping_ms"`
	Router float64  `json:"router_max_ms"`
	Near   bool     `json:"already_at_router"`
	Also   []string `json:"also_on"`
}

type detailEvent struct {
	Start  string                        `json:"start"`
	End    string                        `json:"end"`
	Place  string                        `json:"place"`
	Target string                        `json:"target,omitempty"`
	Down   bool                          `json:"no_internet"`
	Max    float64                       `json:"max_ping_ms"`
	Moved  *float64                      `json:"download_mbit"` // while packets were being lost
	Up     *float64                      `json:"upload_mbit"`
	Full   *bool                         `json:"line_full"` // null without a Speedtest to compare with
	Loss   map[string]map[string]float64 `json:"loss_percent"`
}

// how much was lost while the line was this full; 100 percent is the best Speedtest
type detailLoad struct {
	From    int     `json:"load_from_percent"`
	To      int     `json:"load_to_percent"`
	Minutes int     `json:"minutes"`
	Sent    int     `json:"sent"`
	Lost    int     `json:"lost"`
	Loss    float64 `json:"loss_percent"`
}

type detailSpeed struct {
	Time     string   `json:"time"`
	Device   string   `json:"device"`
	Down     float64  `json:"download_mbit"`
	Up       float64  `json:"upload_mbit"`
	Ping     *float64 `json:"ping_ms"`
	PingDown *float64 `json:"ping_download_ms"`
	PingUp   *float64 `json:"ping_upload_ms"`
}

type detailTrace struct {
	Time   string `json:"time"`
	Device string `json:"device"`
	Tool   string `json:"tool"`
	Text   string `json:"text"`
}

func (s *Server) detail(x *extract) (*detail, error) {
	when := func(t int64) string { return time.Unix(t, 0).Format(iso) }
	some := func(v float64, ok bool) *float64 {
		if !ok {
			return nil
		}
		v = round2(v)
		return &v
	}
	n := x.site.newest()
	d := &detail{Location: x.site.ID, Name: x.site.Name, ISP: s.ispName(x.mac), ASN: n.ASN, From: x.from.Format(iso), To: when(min(x.end(), time.Now().Unix())),
		Devices: []detailDev{}, Targets: []detailAim{}, Results: []detailSum{}, Jumps: []detailJump{}, Events: []detailEvent{}}
	for _, k := range x.keys {
		d.Targets = append(d.Targets, detailAim{s.plainName(k), s.addrOf(k, n)})
	}
	list, err := s.seen(x)
	if err != nil {
		return nil, err
	}
	for _, o := range list {
		link := "cable"
		if o.link == "wifi" {
			link = "wifi"
		}
		d.Devices = append(d.Devices, detailDev{o.id, link, when(o.from), when(o.to), o.seconds, len(o.highs), len(o.jumps)})
		for _, k := range x.keys {
			y, ok := o.sums[k]
			if !ok {
				continue
			}
			got, spread := y.Lost < y.Sent, y.Spread.count() >= leastSpread
			d.Results = append(d.Results, detailSum{o.id, s.plainName(k), y.Sent, y.Lost, math.Round(y.loss()*1e4) / 1e4, some(y.Avg, got),
				some(min(y.Spread.under(0.95), y.Max), spread), some(min(y.Spread.under(0.99), y.Max), spread), some(y.Max, got), some(y.Jitter, y.Pairs > 0)})
		}
	}
	for _, t := range jumpMinutes(list) {
		for _, o := range list {
			j, ok := o.jumps[t]
			if !ok {
				continue
			}
			also := []string{}
			for _, p := range list {
				if _, too := p.jumps[t]; too && p.id != o.id {
					also = append(also, p.id)
				}
			}
			d.Jumps = append(d.Jumps, detailJump{when(t), o.id, round2(j.high), round2(j.router), j.near, also})
		}
	}
	best := s.st.capacity(x.site.numbers())
	for _, g := range x.events {
		e := detailEvent{Start: when(g.a), End: when(g.b), Down: g.down, Max: round2(g.peak), Loss: map[string]map[string]float64{}}
		place, target, _ := strings.Cut(g.place, ":")
		e.Place = map[string]string{placeLAN: "device_to_router", placeISP: "isp", "one": "single_target", placeFull: "upload_full", placePing: "high_ping"}[place]
		if target != "" {
			e.Target = s.plainName(target)
		}
		traffic, err := s.loadOf(g, best)
		if err != nil {
			return nil, err
		}
		e.Moved, e.Up = some(traffic.down, traffic.ok), some(traffic.up, traffic.ok)
		if full := traffic.full(best); traffic.ok && best.known() {
			e.Full = &full
		}
		for _, o := range x.devs {
			if !slices.Contains(g.devs, o.n) {
				continue
			}
			sums, err := s.st.sums(o.n, []int64{g.router}, g.a, g.b)
			if err != nil {
				return nil, err
			}
			one := map[string]float64{}
			for _, k := range x.keys {
				if y, ok := sums[k]; ok {
					one[s.plainName(k)] = round2(y.loss())
				}
			}
			e.Loss[o.id] = one
		}
		d.Events = append(d.Events, e)
		if x.wish.MTR {
			for _, t := range s.traces(g.router, g.a, g.b) {
				one := detailTrace{when(t["t"].(int64)), t["dev"].(string), t["tool"].(string), t["text"].(string)}
				if !slices.Contains(d.Traces, one) { // two events close together share it
					d.Traces = append(d.Traces, one)
				}
			}
		}
	}
	byLoad, err := s.lossByLoad(x, best)
	if err != nil {
		return nil, err
	}
	for _, l := range byLoad {
		d.Loads = append(d.Loads, detailLoad{int(100*l.from + .5), int(100*l.to + .5), l.minutes, l.sent, l.lost, math.Round(l.loss()*1e4) / 1e4})
	}
	if !x.wish.Speedtest {
		return d, nil
	}
	ids := []int64{}
	for _, o := range x.devs {
		ids = append(ids, o.n)
	}
	rows, err := s.st.db.Query(`SELECT dev,t,down,up,ping,ping_down,ping_up FROM speed WHERE state='ok' AND dev IN `+in(ids)+` AND router IN `+in(x.site.numbers())+` AND t>=? AND t<? ORDER BY t`, x.from.Unix(), x.end())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var dev, t int64
		var down, up, ping, full, sending float64
		if err := rows.Scan(&dev, &t, &down, &up, &ping, &full, &sending); err != nil {
			return nil, err
		}
		d.Speeds = append(d.Speeds, detailSpeed{when(t), x.names[dev], round2(down), round2(up), some(ping, ping > 0), some(full, full > 0), some(sending, sending > 0)})
	}
	return d, rows.Err()
}

func (s *Server) details(list []*extract) ([]*detail, error) {
	out := []*detail{}
	for _, x := range list {
		d, err := s.detail(x)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Server) writeJSON(list []*extract, w io.Writer) error {
	all, err := s.details(list)
	if err != nil {
		return err
	}
	var out any = all[0]
	if list[0].wish.Location == everywhere {
		out = M{"locations": all}
	}
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(out)
}

// writeCSV puts the tables one under another, each with its name above it and an empty line
// after it. The minutes, which are by far the longest, come last.
func (s *Server) writeCSV(list []*extract, w io.Writer) error {
	all, err := s.details(list)
	if err != nil {
		return err
	}
	c := csv.NewWriter(w)
	defer c.Flush()
	first := true
	title := func(name string, head ...string) {
		if !first {
			c.Flush()
			io.WriteString(w, "\n")
		}
		first = false
		c.Write([]string{name})
		c.Write(head)
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	p := func(v *float64) string {
		if v == nil {
			return ""
		}
		return f(*v)
	}
	yes := map[bool]string{true: "da", false: "ne"}

	title("merenje", "lokacija", "uredjaj", "veza", "mereno_od", "mereno_do", "mereno_s", "minuta", "minuta_sa_skokom")
	for _, d := range all {
		for _, o := range d.Devices {
			c.Write([]string{d.Location, o.Device, map[string]string{"cable": "kabl", "wifi": "wifi"}[o.Link], o.From, o.To, strconv.Itoa(o.Seconds), strconv.Itoa(o.Minutes), strconv.Itoa(o.Jumps)})
		}
	}
	title("zbirni rezultati", "lokacija", "uredjaj", "cilj", "poslato", "izgubljeno", "gubitak_%", "prosek_ms", "p95_ms", "p99_ms", "najvise_ms", "jitter_ms")
	for _, d := range all {
		for _, o := range d.Results {
			c.Write([]string{d.Location, o.Device, o.Target, strconv.Itoa(o.Sent), strconv.Itoa(o.Lost), f(o.Loss), p(o.Avg), p(o.P95), p(o.P99), p(o.Max), p(o.Jitter)})
		}
	}
	title("skokovi pinga", "lokacija", "vreme", "uredjaj", "najvisi_ping_ms", "ruter_ms", "vec_do_rutera", "istovremeno_na")
	for _, d := range all {
		for _, o := range d.Jumps {
			c.Write([]string{d.Location, o.Time, o.Device, f(o.Max), f(o.Router), yes[o.Near], strings.Join(o.Also, " ")})
		}
	}
	title("periodi sa gubitkom", "lokacija", "pocetak", "kraj", "mesto", "bez_interneta", "najvisi_ping_ms", "preuzimanje_mbit", "slanje_mbit", "puna_veza", "uredjaj", "cilj", "gubitak_%")
	for _, d := range all {
		for _, e := range d.Events {
			place := map[string]string{"device_to_router": "do rutera", "isp": "provajder", "single_target": "jedan cilj", "upload_full": "zaguseno slanje", "high_ping": "visok ping"}[e.Place]
			full := ""
			if e.Full != nil {
				full = yes[*e.Full]
			}
			for _, dev := range slices.Sorted(maps.Keys(e.Loss)) {
				for _, k := range d.Targets {
					if v, ok := e.Loss[dev][k.Target]; ok {
						c.Write([]string{d.Location, e.Start, e.End, place, yes[e.Down], f(e.Max), p(e.Moved), p(e.Up), full, dev, k.Target, f(v)})
					}
				}
			}
		}
	}
	title("gubitak po opterecenju veze", "lokacija", "opterecenje_od_%", "opterecenje_do_%", "minuta", "poslato", "izgubljeno", "gubitak_%")
	for _, d := range all {
		for _, o := range d.Loads {
			c.Write([]string{d.Location, strconv.Itoa(o.From), strconv.Itoa(o.To), strconv.Itoa(o.Minutes), strconv.Itoa(o.Sent), strconv.Itoa(o.Lost), f(o.Loss)})
		}
	}
	if list[0].wish.Speedtest {
		title("speedtest", "lokacija", "vreme", "uredjaj", "preuzimanje_mbit", "slanje_mbit", "ping_ms", "ping_preuzimanje_ms", "ping_slanje_ms")
		for _, d := range all {
			for _, o := range d.Speeds {
				c.Write([]string{d.Location, o.Time, o.Device, f(o.Down), f(o.Up), p(o.Ping), p(o.PingDown), p(o.PingUp)})
			}
		}
	}
	if list[0].wish.MTR {
		title("putanja paketa", "lokacija", "vreme", "uredjaj", "alat", "red")
		for _, d := range all {
			for _, o := range d.Traces {
				for line := range strings.Lines(o.Text) {
					if line = strings.TrimRight(line, "\r\n "); line != "" {
						c.Write([]string{d.Location, o.Time, o.Device, o.Tool, line})
					}
				}
			}
		}
	}
	title("po minutima", "vreme", "uredjaj", "lokacija", "cilj", "adresa", "poslato", "primljeno", "ping_ms", "najvisi_ping_ms", "jitter_ms", "speedtest")
	for _, x := range list {
		if err := s.minutes(x, c); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) minutes(x *extract, c *csv.Writer) error {
	limit := 10_000_000
	if x.wish.Preview {
		limit = 40
	}
	ids := []int64{}
	for _, d := range x.devs {
		ids = append(ids, d.n)
	}
	busy := ` FROM speed WHERE state<>'skip' AND router IN ` + in(x.site.numbers())
	rows, err := s.st.db.Query(`SELECT m.t,m.dev,k.key,m.router,m.sent,m.lost,m.av,m.mx,COALESCE(j.total/NULLIF(j.pairs,0),-1),
		m.t IN (SELECT t-t%60`+busy+` UNION SELECT t+40-(t+40)%60`+busy+`)
		FROM minute m JOIN target k ON k.n=m.tgt LEFT JOIN jitter j ON j.dev=m.dev AND j.tgt=m.tgt AND j.t=m.t AND j.router=m.router
		WHERE m.dev IN `+in(ids)+` AND m.router IN `+in(x.site.numbers())+` AND m.t>=? AND m.t<? ORDER BY m.t,m.dev,m.tgt LIMIT ?`, x.from.Unix(), x.end(), limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	routers := map[int64]routerInfo{}
	for _, r := range x.site.Routers {
		routers[r.N] = r
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
	for rows.Next() {
		var t, dev, router int64
		var key string
		var sent, lost int
		var avg, high, jitter float64
		var test bool
		if err := rows.Scan(&t, &dev, &key, &router, &sent, &lost, &avg, &high, &jitter, &test); err != nil {
			return err
		}
		ping, most, change, speed := "", "", "", "ne"
		if lost < sent {
			ping, most = number(avg), number(high)
		}
		if jitter >= 0 {
			change = number(jitter)
		}
		if test {
			speed = "da"
		}
		c.Write([]string{time.Unix(t, 0).Format(iso), x.names[dev], x.site.ID, s.plainName(key), s.addrOf(key, routers[router]), strconv.Itoa(sent), strconv.Itoa(sent - lost), ping, most, change, speed})
	}
	return rows.Err()
}

const iso = "2006-01-02T15:04:05-07:00"

var plain = map[string]string{wire.KeyRouter: "ruter", wire.KeyISP: "provajder"}

func (s *Server) plainName(key string) string {
	if n := plain[key]; n != "" {
		return n
	}
	return slug(s.targetName(key, ""), key)
}
