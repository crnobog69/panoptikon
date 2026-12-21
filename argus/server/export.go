package server

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"panoptikon/argus/report"
	"panoptikon/shared/wire"
)

type exportWish struct {
	From, To, Location, Where, Customer, Number string
	Town, Signed                                string // where and when it was signed
	MTR, Speedtest, Sign, Preview               bool
}

// everywhere asks for all locations in one export.
const everywhere = "*"

// extract is everything one location puts into an export.
type extract struct {
	wish     exportWish
	from, to time.Time
	site     site
	mac      string
	keys     []string // targets in order
	devs     []deviceInfo
	events   []group
	names    map[int64]string
}

func (s *Server) exportRoutes(m *http.ServeMux) {
	for kind, f := range map[string]func([]*extract, io.Writer) error{"pdf": s.writePDF, "csv": s.writeCSV, "json": s.writeJSON} {
		types := map[string]string{"pdf": "application/pdf", "csv": "text/csv; charset=utf-8", "json": "application/json; charset=utf-8"}
		m.HandleFunc("POST /api/export/"+kind, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			list, err := s.extracts(r)
			if err != nil {
				complain(w, 400, err)
				return
			}
			var b strings.Builder
			if err := f(list, &b); err != nil {
				complain(w, 500, err)
				return
			}
			x, name := list[0], list[0].site.ID
			if x.wish.Location == everywhere {
				name = "sve-lokacije"
			}
			w.Header().Set("Content-Type", types[kind])
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="argus-%s-%s.%s"`, name, x.to.Format("2006-01-02"), kind))
			io.WriteString(w, b.String())
		})
	}
}

// extracts reads the wish and gathers what it asks for, one extract for every location.
func (s *Server) extracts(r *http.Request) ([]*extract, error) {
	base := extract{names: s.idByNumber()}
	if err := input(r, &base.wish); err != nil {
		return nil, err
	}
	var err, err2 error
	base.from, err = time.ParseInLocation("2006-01-02", base.wish.From, time.Local)
	base.to, err2 = time.ParseInLocation("2006-01-02", base.wish.To, time.Local)
	switch {
	case err != nil || err2 != nil:
		return nil, errors.New("изабери оба датума")
	case base.to.Before(base.from):
		return nil, errors.New("почетак је после краја")
	case base.to.Sub(base.from) > 400*24*time.Hour:
		return nil, errors.New("највише 400 дана одједном")
	}
	if base.wish.Location != everywhere {
		base.site, err = s.pick(base.wish.Location)
		if err != nil {
			return nil, err
		}
		x, err := s.extract(base)
		return []*extract{x}, err
	}
	var list []*extract
	for _, place := range s.sites() {
		if len(place.Routers) == 0 {
			continue
		}
		one := base
		one.site = place
		x, err := s.extract(one)
		if err != nil {
			return nil, err
		}
		if len(x.devs) > 0 {
			list = append(list, x)
		}
	}
	if len(list) == 0 {
		return nil, errors.New("у овом периоду нема мерења")
	}
	return list, nil
}

func (s *Server) extract(x extract) (*extract, error) {
	x.mac = x.site.newest().MAC
	x.keys = []string{wire.KeyRouter, wire.KeyISP}
	for _, t := range s.cfg.current().Targets {
		x.keys = append(x.keys, t.Addr)
	}
	x.devs = s.present(x.site.numbers(), x.from.Unix(), x.end())
	list, err := s.st.events(x.from.Unix(), x.end())
	if err != nil {
		return nil, err
	}
	for _, g := range list {
		if slices.Contains(x.site.numbers(), g.router) && (x.wish.Where == "all" || g.place == placeISP) {
			x.events = append(x.events, g)
		}
	}
	return &x, nil
}

func (x *extract) end() int64 { return x.to.AddDate(0, 0, 1).Unix() }

// witness is the device whose numbers stand in the report for an event: Argus when it saw
// it, else the first in the config's order.
func (x *extract) witness(g group) (deviceInfo, bool) {
	for _, d := range x.devs {
		if slices.Contains(g.devs, d.n) {
			return d, true
		}
	}
	return deviceInfo{}, false
}

func (s *Server) addrOf(key string, r routerInfo) string {
	switch key {
	case wire.KeyRouter:
		return r.Gateway
	case wire.KeyISP:
		if p := s.ispFor(r.MAC); p != "" {
			return p
		}
		return r.Hop
	}
	return key
}

const day = "02.01.2006."

func (s *Server) writePDF(list []*extract, w io.Writer) error {
	now, x := time.Now(), list[0]
	key := "report:" + now.Format("2006-01-02")
	n, _ := strconv.Atoi(s.st.get(key))
	if n++; !x.wish.Preview {
		s.st.put(key, strconv.Itoa(n))
	}
	r := report.Report{Number: fmt.Sprintf("%s-%02d", now.Format("2006-01-02"), n), From: x.from.Format(day), To: x.to.Format(day), Made: now.Format(day + " 15:04"),
		About: []report.Row{{Label: "Корисник", Value: short(x.wish.Customer, 120)}}}
	for _, x := range list {
		p, err := s.part(x)
		if err != nil {
			return err
		}
		about := []report.Row{{Label: "Број корисника", Mono: true}, {Label: "Провајдер", Value: s.providerOf(x)}}
		if x.wish.Location == everywhere {
			if l := s.cfg.current().location(x.site.ID); l != nil {
				about[0].Value = l.Customer
			}
			p.Name, p.About = x.site.Name, about
			if !x.site.Known { // two nameless networks would look the same
				p.Name += ", рутер " + x.site.newest().Gateway
			}
		} else {
			about[0].Value = short(x.wish.Number, 60)
			r.About = append(r.About, about...)
		}
		r.Parts = append(r.Parts, *p)
	}
	r.About = append(r.About, report.Row{Label: "Датум израде", Value: now.Format(day)})
	r.Signed = short(x.wish.Town, 60)
	if t, err := time.ParseInLocation("2006-01-02", x.wish.Signed, time.Local); err == nil {
		r.Signed = strings.TrimPrefix(r.Signed+", "+t.Format(day), ", ")
	}
	if x.wish.Sign {
		r.Signature = s.signature()
	}
	b, err := report.Write(r)
	if err == nil {
		_, err = w.Write(b)
	}
	return err
}

func (s *Server) providerOf(x *extract) string {
	isp := s.ispName(x.mac)
	if n := x.site.newest().ASN; n != "" {
		isp = strings.TrimSpace(isp + " (" + n + ")")
	}
	return isp
}

// part is what the report says about one location.
func (s *Server) part(x *extract) (*report.Part, error) {
	r, net := &report.Part{}, x.site.newest()
	seen := []string{}
	for _, d := range x.devs {
		link := "каблом на рутеру"
		if d.link == "wifi" {
			link = "Wi-Fi"
		}
		seen = append(seen, d.id+", "+link)
	}
	label := "Уређај"
	if len(seen) > 1 {
		label = "Уређаји"
	}
	r.Method = []report.Row{{Label: label, Value: strings.Join(seen, "\n")}, {Label: "Учесталост", Value: "један пинг у секунди ка сваком циљу"}}
	for i, k := range x.keys {
		name := s.targetName(k, x.mac)
		if k == wire.KeyISP {
			name = strings.TrimPrefix(name, "Провајдер, ") + ", први одзив иза рутера"
		}
		if a := s.addrOf(k, net); a != "" {
			name += ", " + a
		}
		r.Method = append(r.Method, report.Row{Label: fmt.Sprintf("Циљ %d", i+1), Value: name})
	}

	if err := s.totalTable(x, r); err != nil {
		return nil, err
	}

	all := x.wish.Where == "all"
	many := false
	for _, g := range x.events {
		if d, ok := x.witness(g); ok && len(x.devs) > 0 && d.id != x.devs[0].id {
			many = true
		}
	}
	cols := []report.Column{{Head: "Р. бр.", Width: 9}, {Head: "Почетак", Width: 19, Mono: true}, {Head: "Трајање", Width: 14, Right: true}}
	if many {
		cols = append(cols, report.Column{Head: "Уређај", Width: 15})
	}
	if all {
		cols = append(cols, report.Column{Head: "Место", Width: 25})
	}
	cols = append(cols, report.Column{Head: "Послато", Width: 14, Right: true, Mono: true})
	keys := x.keys[:min(len(x.keys), 6)]
	first := len(cols)
	for _, k := range keys {
		cols = append(cols, report.Column{Head: strings.TrimPrefix(s.targetName(k, x.mac), "Провајдер, "), Width: 16, Right: true, Mono: true})
	}
	if all {
		cols = append(cols, report.Column{Head: "Највиши пинг", Width: 14, Right: true, Mono: true})
	}
	lossy := map[[2]int]bool{}
	for i, g := range x.events {
		d, ok := x.witness(g)
		if !ok {
			continue
		}
		sums, err := s.st.sums(d.n, []int64{g.router}, g.a, g.b)
		if err != nil {
			return nil, err
		}
		row := []string{fmt.Sprintf("%d.", i+1), time.Unix(g.a, 0).Format(day + " 15:04"), duration(g.b - g.a)}
		if many {
			row = append(row, d.id)
		}
		if all {
			row = append(row, s.whereText(g.place, g.down, x.mac))
		}
		sent := 0
		for _, y := range sums {
			sent = max(sent, y.Sent)
		}
		row = append(row, strconv.Itoa(sent))
		for j, k := range keys {
			y, ok := sums[k]
			if !ok {
				row = append(row, "–")
				continue
			}
			row = append(row, decimal(y.loss(), 1)+" %")
			lossy[[2]int{len(r.Loss.Rows), first + j}] = y.Lost > 0
		}
		if all {
			peak := "–"
			if g.peak > 0 {
				peak = fmt.Sprintf("%.0f ms", g.peak)
			}
			row = append(row, peak)
		}
		r.Loss.Rows = append(r.Loss.Rows, row)
		if x.wish.MTR {
			for _, t := range s.traces(g.router, g.a, g.b) {
				tool := "мерио " + t["tool"].(string)
				r.Traces = append(r.Traces, report.Trace{Caption: fmt.Sprintf("Уз ред %d, %s, %s, %s", i+1, t["dev"], time.Unix(t["t"].(int64), 0).Format(day+" 15:04"), tool), Text: t["text"].(string)})
			}
		}
	}
	r.Loss.Columns, r.Loss.Bold = cols, func(i, j int) bool { return lossy[[2]int{i, j}] }
	if len(r.Loss.Rows) > 0 {
		r.LossNote = "Послато: број пингова ка сваком циљу."
	}
	r.TraceTitle = "Путања пакета"
	if x.wish.Speedtest {
		var err error
		if r.Speed, err = s.speedTable(x); err != nil {
			return nil, err
		}
		r.SpeedNote = "Мерено преко speed.cloudflare.com."
	}
	return r, nil
}

// share is a loss that does not pretend to be zero when something was lost.
func share(percent float64) string {
	if percent > 0 && percent < 0.01 {
		return "< 0,01 %"
	}
	return decimal(percent, 2) + " %"
}

// grouped writes 565130 as 565.130.
func grouped(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// totalTable says how long was really measured and what came out of all of it.
func (s *Server) totalTable(x *extract, r *report.Part) error {
	r.Total.Columns = []report.Column{{Head: "Уређај", Width: 18}, {Head: "Циљ", Width: 34}, {Head: "Послато", Width: 18, Right: true, Mono: true}, {Head: "Изгубљено", Width: 20, Right: true, Mono: true}, {Head: "Губитак", Width: 18, Right: true, Mono: true},
		{Head: "Просечан пинг", Width: 22, Right: true, Mono: true}, {Head: "Највиши пинг", Width: 22, Right: true, Mono: true}, {Head: "Jitter", Width: 18, Right: true, Mono: true}}
	const stamp = day + " 15:04"
	ms := func(v float64) string { return decimal(v, 1) + " ms" }
	times, from, jitter := []string{}, int64(0), int64(0)
	for _, d := range x.devs {
		sums, err := s.st.totals(d.n, x.site.numbers(), x.from.Unix(), x.end())
		if err != nil {
			return err
		}
		var a, b int64
		sent := 0 // one ping a second, so this is also how many seconds were measured
		for _, k := range x.keys {
			y, ok := sums[k]
			if !ok {
				continue
			}
			if a == 0 || y.From < a {
				a = y.From
			}
			b, sent = max(b, y.To), max(sent, y.Sent)
			row := []string{d.id, strings.TrimPrefix(s.targetName(k, x.mac), "Провајдер, "), grouped(y.Sent), grouped(y.Lost), share(y.loss()), "–", "–", "–"}
			if y.Lost < y.Sent {
				row[5], row[6] = ms(y.Avg), ms(y.Max)
			}
			if y.Pairs > 0 {
				row[7] = ms(y.Jitter)
				if jitter == 0 || y.JFrom < jitter {
					jitter = y.JFrom
				}
			}
			r.Total.Rows = append(r.Total.Rows, row)
		}
		if sent == 0 {
			continue
		}
		if from == 0 || a < from {
			from = a
		}
		line := fmt.Sprintf("%s, од %s до %s", duration(int64(sent)), time.Unix(a, 0).Format(stamp), time.Unix(min(b, time.Now().Unix()), 0).Format(stamp))
		if len(x.devs) > 1 {
			line = d.id + ": " + line
		}
		times = append(times, line)
	}
	if len(times) == 0 {
		return nil
	}
	at := min(len(r.Method), 1) // right under the devices
	r.Method = slices.Insert(r.Method, at, report.Row{Label: "Трајање мерења", Value: strings.Join(times, "\n")})
	r.TotalNote = "Минути у којима је рађен Speedtest нису урачунати."
	if jitter > 0 {
		r.TotalNote += " Jitter: просечна разлика између два узастопна пинга"
		if jitter-from > 3600 {
			r.TotalNote += ", мерен од " + time.Unix(jitter, 0).Format(stamp)
		}
		r.TotalNote += "."
	}
	return nil
}

func duration(sec int64) string {
	switch {
	case sec < 60:
		return fmt.Sprintf("%d с", sec)
	case sec < 3600:
		return fmt.Sprintf("%d мин", (sec+30)/60)
	}
	return fmt.Sprintf("%d h %d мин", sec/3600, sec%3600/60)
}

func (s *Server) speedTable(x *extract) (*report.Table, error) {
	t := &report.Table{Columns: []report.Column{{Head: "Уређај", Width: 24}, {Head: "Мерено", Width: 34}, {Head: "Број мерења", Width: 18, Right: true, Mono: true}, {Head: "Најмање", Width: 18, Right: true, Mono: true}, {Head: "Просек", Width: 18, Right: true, Mono: true}, {Head: "Највише", Width: 18, Right: true, Mono: true}}}
	for _, d := range x.devs {
		for _, c := range [][2]string{{"Преузимање, Mbit/s", "down"}, {"Слање, Mbit/s", "up"}} {
			var n int
			var low, avg, high float64
			if err := s.st.db.QueryRow(`SELECT COUNT(*),COALESCE(MIN(`+c[1]+`),0),COALESCE(AVG(`+c[1]+`),0),COALESCE(MAX(`+c[1]+`),0) FROM speed WHERE dev=? AND state='ok' AND t>=? AND t<? AND router IN `+in(x.site.numbers()), d.n, x.from.Unix(), x.end()).Scan(&n, &low, &avg, &high); err != nil {
				return nil, err
			}
			if n > 0 {
				t.Rows = append(t.Rows, []string{d.id, c[0], strconv.Itoa(n), decimal(low, 1), decimal(avg, 1), decimal(high, 1)})
			}
		}
	}
	if len(t.Rows) == 0 {
		return nil, nil
	}
	return t, nil
}

const iso = "2006-01-02T15:04:05-07:00"

var plain = map[string]string{wire.KeyRouter: "ruter", wire.KeyISP: "provajder"}

func (s *Server) plainName(key string) string {
	if n := plain[key]; n != "" {
		return n
	}
	return slug(s.targetName(key, ""), key)
}

func (s *Server) writeCSV(list []*extract, w io.Writer) error {
	c := csv.NewWriter(w)
	defer c.Flush()
	c.Write([]string{"vreme", "uredjaj", "lokacija", "cilj", "adresa", "poslato", "primljeno", "ping_ms"})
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
	rows, err := s.st.db.Query(`SELECT minute.t,dev,k.key,router,sent,lost,av FROM minute JOIN target k ON k.n=tgt WHERE dev IN `+in(ids)+` AND router IN `+in(x.site.numbers())+` AND t>=? AND t<? ORDER BY minute.t,dev,tgt LIMIT ?`, x.from.Unix(), x.end(), limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	routers := map[int64]routerInfo{}
	for _, r := range x.site.Routers {
		routers[r.N] = r
	}
	for rows.Next() {
		var t, dev, router int64
		var key string
		var sent, lost int
		var avg float64
		if err := rows.Scan(&t, &dev, &key, &router, &sent, &lost, &avg); err != nil {
			return err
		}
		ping := ""
		if lost < sent {
			ping = strconv.FormatFloat(avg, 'f', 1, 64)
		}
		c.Write([]string{time.Unix(t, 0).Format(iso), x.names[dev], x.site.ID, s.plainName(key), s.addrOf(key, routers[router]), strconv.Itoa(sent), strconv.Itoa(sent - lost), ping})
	}
	return rows.Err()
}

func (s *Server) writeJSON(list []*extract, w io.Writer) error {
	var out any
	places := []M{}
	for _, x := range list {
		one, err := s.eventsOf(x)
		if err != nil {
			return err
		}
		places = append(places, one)
		out = one
	}
	if list[0].wish.Location == everywhere {
		out = M{"locations": places}
	}
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(out)
}

func (s *Server) eventsOf(x *extract) (M, error) {
	n := x.site.newest()
	events := []M{}
	for _, g := range x.events {
		loss := M{}
		for _, d := range x.devs {
			if !slices.Contains(g.devs, d.n) {
				continue
			}
			sums, err := s.st.sums(d.n, []int64{g.router}, g.a, g.b)
			if err != nil {
				return nil, err
			}
			one := M{}
			for _, k := range x.keys {
				if y, ok := sums[k]; ok {
					one[s.plainName(k)] = round2(y.loss())
				}
			}
			loss[d.id] = one
		}
		place, _, _ := strings.Cut(g.place, ":")
		events = append(events, M{"start": time.Unix(g.a, 0).Format(iso), "end": time.Unix(g.b, 0).Format(iso), "place": map[string]string{placeLAN: "device_to_router", placeISP: "isp", "one": "single_target", placeFull: "upload_full", placePing: "high_ping"}[place],
			"no_internet": g.down, "max_ping_ms": round2(g.peak), "loss_percent": loss})
	}
	return M{"location": x.site.ID, "isp": s.ispName(x.mac), "asn": n.ASN, "from": x.from.Format(iso), "to": time.Unix(min(x.end(), time.Now().Unix()), 0).Format(iso), "events": events}, nil
}
