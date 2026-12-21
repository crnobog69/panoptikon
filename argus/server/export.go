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
	left     bool // there was loss somewhere else, which this export was not asked for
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
		switch {
		case !slices.Contains(x.site.numbers(), g.router):
		case x.wish.Where == "all" || g.place == placeISP:
			x.events = append(x.events, g)
		case g.place != placePing && g.place != placeFull:
			x.left = true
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
		number, name := short(x.wish.Number, 60), ""
		if x.wish.Location == everywhere {
			number, name = "", x.site.Name
			if l := s.cfg.current().location(x.site.ID); l != nil {
				number = l.Customer
			}
			if !x.site.Known { // two nameless networks would look the same
				name += ", рутер " + x.site.newest().Gateway
			}
		}
		about := []report.Row{{Label: "Провајдер", Value: s.providerOf(x)}}
		if number != "" {
			about = append(about, report.Row{Label: "Кориснички број", Value: number, Mono: true})
		}
		if about = append(about, p.About...); name != "" {
			p.Name, p.About = name, about
		} else {
			r.About, p.About = append(r.About, about...), nil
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

	if err := s.totalTables(x, r); err != nil {
		return nil, err
	}

	loss, traces := report.Table{}, []report.Trace{}
	all := x.wish.Where == "all"
	many := false
	for _, g := range x.events {
		if d, ok := x.witness(g); ok && len(x.devs) > 0 && d.id != x.devs[0].id {
			many = true
		}
	}
	cols := []report.Column{{Head: "Р. бр.", Width: 11}, {Head: "Почетак", Width: 19, Mono: true}, {Head: "Трајање", Width: 14, Right: true}}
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
			lossy[[2]int{len(loss.Rows), first + j}] = y.Lost > 0
		}
		if all {
			peak := "–"
			if g.peak > 0 {
				peak = fmt.Sprintf("%.0f ms", g.peak)
			}
			row = append(row, peak)
		}
		loss.Rows = append(loss.Rows, row)
		if x.wish.MTR {
			for _, t := range s.traces(g.router, g.a, g.b) {
				tool := "мерио " + t["tool"].(string)
				traces = append(traces, report.Trace{Caption: fmt.Sprintf("Уз ред %d, %s, %s, %s", i+1, t["dev"], time.Unix(t["t"].(int64), 0).Format(day+" 15:04"), tool), Text: t["text"].(string)})
			}
		}
	}
	loss.Columns, loss.Bold = cols, func(i, j int) bool { return lossy[[2]int{i, j}] }
	where, note, title := "", "", "Периоди са губитком"
	if x.left {
		where = " код провајдера"
	}
	if len(loss.Rows) > 0 {
		slow := ""
		if slices.ContainsFunc(x.events, func(g group) bool { return g.place == placePing || g.place == placeFull }) {
			title, slow = "Периоди са губитком или високим пингом", ", или је пинг остао далеко изнад уобичајеног"
		}
		note = fmt.Sprintf("Наведено је време у ком је губитак%s био %.0f %% или више%s. Послато: број пингова ка сваком циљу.", where, minLoss, slow)
	}
	r.Sections = append(r.Sections, report.Section{Title: title, Table: loss, Note: note, Empty: fmt.Sprintf("У овом периоду није било губитка%s од %.0f %% или више.", where, minLoss)})
	if len(traces) > 0 {
		r.Sections = append(r.Sections, report.Section{Title: "Путања пакета", Traces: traces})
	}
	if x.wish.Speedtest {
		if err := s.speedTables(x, r); err != nil {
			return nil, err
		}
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

// totalTables says how long was really measured, what came out of all of it, and whether the
// ping jumped on several devices at once.
func (s *Server) totalTables(x *extract, r *report.Part) error {
	number := func(head string, width float64) report.Column {
		return report.Column{Head: head, Width: width, Right: true, Mono: true}
	}
	all := report.Table{Columns: []report.Column{{Head: "Уређај", Width: 17}, {Head: "Циљ", Width: 28}, number("Послато", 17), number("Изгубљено", 19), number("Губитак", 17),
		number("Просек, ms", 13), number("P95, ms", 11), number("P99, ms", 11), number("Највише, ms", 16), number("Jitter, ms", 12)}}
	const stamp = day + " 15:04"
	when := func(t int64) string { return time.Unix(t, 0).Format(stamp) }
	type seen struct {
		id              string
		minutes, jumped map[int64]bool
	}
	var list []seen
	var times []string
	var from, to, jitter, spread int64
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
			a, b, sent = earlier(a, y.From), max(b, y.To), max(sent, y.Sent)
			row := []string{d.id, strings.TrimPrefix(s.targetName(k, x.mac), "Провајдер, "), grouped(y.Sent), grouped(y.Lost), share(y.loss()), "–", "–", "–", "–", "–"}
			if y.Lost < y.Sent {
				row[5], row[8] = decimal(y.Avg, 1), decimal(y.Max, 1)
			}
			if y.Spread.count() >= 100 { // below that the 99th of 100 means nothing
				row[6], row[7] = decimal(min(y.Spread.under(0.95), y.Max), 1), decimal(min(y.Spread.under(0.99), y.Max), 1)
				spread = earlier(spread, y.SFrom)
			}
			if y.Pairs > 0 {
				row[9] = decimal(y.Jitter, 1)
				jitter = earlier(jitter, y.JFrom)
			}
			all.Rows = append(all.Rows, row)
		}
		if sent == 0 {
			continue
		}
		b = min(b, time.Now().Unix())
		from, to = earlier(from, a), max(to, b)
		line := duration(int64(sent))
		if len(x.devs) > 1 {
			line = fmt.Sprintf("%s: %s, од %s до %s", d.id, line, when(a), when(b))
		}
		times = append(times, line)
		one := seen{id: d.id}
		if one.minutes, one.jumped, err = s.st.jumps(d.n, x.site.numbers(), x.from.Unix(), x.end(), sums); err != nil {
			return err
		}
		list = append(list, one)
	}
	if len(times) == 0 {
		return nil
	}
	r.About = append(r.About, report.Row{Label: "Стварно мерено", Value: "од " + when(from) + " до " + when(to)})
	at := min(len(r.Method), 1) // right under the devices
	r.Method = slices.Insert(r.Method, at, report.Row{Label: "Трајање мерења", Value: strings.Join(times, "\n")})

	since := func(t int64) string {
		if t-from > 3600 {
			return ", мерено од " + when(t)
		}
		return ""
	}
	note := "Минути у којима је рађен Speedtest нису урачунати."
	if spread > 0 {
		note += " P95 и P99: толико или мање је трајало 95 %, односно 99 % пингова" + since(spread) + "."
	}
	if jitter > 0 {
		note += " Jitter: просечна разлика између два узастопна пинга" + since(jitter) + "."
	}
	r.Sections = append(r.Sections, report.Section{Title: "Збирни резултати", Table: all, Note: note})

	jumps := report.Table{Columns: []report.Column{{Head: "Уређај", Width: 24}, number("Минута са скоком", 24), number("Већ до рутера", 24)}}
	if len(list) > 1 {
		jumps.Columns = append(jumps.Columns, number("Истовремено на другом уређају", 32), number("Само на овом уређају", 28))
	}
	alone := false
	for i, d := range list {
		near, shared, own := 0, 0, 0
		for t, close := range d.jumped {
			if close {
				near++
			}
			others, too := false, false
			for j, o := range list {
				if i != j && o.minutes[t] {
					_, also := o.jumped[t]
					others, too = true, too || also
				}
			}
			switch {
			case too:
				shared++
			case others:
				own++
			default:
				alone = true
			}
		}
		row := []string{d.id, fmt.Sprintf("%s од %s", grouped(len(d.jumped)), grouped(len(d.minutes))), grouped(near)}
		if len(list) > 1 {
			row = append(row, grouped(shared), grouped(own))
		}
		jumps.Rows = append(jumps.Rows, row)
	}
	note = fmt.Sprintf("Скок: минут у ком је пинг ка неком циљу на интернету бар %d ms изнад просека.", jumpBy)
	if len(list) > 1 && alone {
		note += " Скокови из времена када је мерио само један уређај нису поређени."
	}
	r.Sections = append(r.Sections, report.Section{Title: "Скокови пинга", Table: jumps, Note: note})
	return nil
}

// earlier is the earlier of two moments, where 0 is none.
func earlier(a, b int64) int64 {
	if a == 0 || b != 0 && b < a {
		return b
	}
	return a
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

func (s *Server) speedTables(x *extract, r *report.Part) error {
	number := func(head string, width float64) report.Column {
		return report.Column{Head: head, Width: width, Right: true, Mono: true}
	}
	fast := report.Table{Columns: []report.Column{{Head: "Уређај", Width: 24}, {Head: "Мерено", Width: 34}, number("Број мерења", 18), number("Најмање", 18), number("Просек", 18), number("Највише", 18)}}
	load := report.Table{Columns: []report.Column{{Head: "Уређај", Width: 24}, number("Без оптерећења, просек", 26), number("Преузимање, просек", 22), number("Преузимање, највише", 22), number("Слање, просек", 18), number("Слање, највише", 18)}}
	for _, d := range x.devs {
		var n int
		var v [11]float64
		if err := s.st.db.QueryRow(`SELECT COUNT(*), COALESCE(MIN(down),0),COALESCE(AVG(down),0),COALESCE(MAX(down),0), COALESCE(MIN(up),0),COALESCE(AVG(up),0),COALESCE(MAX(up),0),
			COALESCE(AVG(NULLIF(ping,0)),0), COALESCE(AVG(NULLIF(ping_down,0)),0),COALESCE(MAX(ping_down),0), COALESCE(AVG(NULLIF(ping_up,0)),0),COALESCE(MAX(ping_up),0)
			FROM speed WHERE dev=? AND state='ok' AND t>=? AND t<? AND router IN `+in(x.site.numbers()), d.n, x.from.Unix(), x.end()).
			Scan(&n, &v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7], &v[8], &v[9], &v[10]); err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		for i, what := range []string{"Преузимање, Mbit/s", "Слање, Mbit/s"} {
			fast.Rows = append(fast.Rows, []string{d.id, what, strconv.Itoa(n), decimal(v[3*i], 1), decimal(v[3*i+1], 1), decimal(v[3*i+2], 1)})
		}
		row := []string{d.id}
		for _, ms := range v[6:] {
			text := "–" // not one ping came back while the line was full
			if ms > 0 {
				text = decimal(ms, 1) + " ms"
			}
			row = append(row, text)
		}
		load.Rows = append(load.Rows, row)
	}
	if len(fast.Rows) > 0 {
		r.Sections = append(r.Sections, report.Section{Title: "Speedtest", Table: fast, Note: "Мерено преко speed.cloudflare.com."},
			report.Section{Title: "Пинг под оптерећењем", Table: load, Note: "Пинг ка Cloudflare док Speedtest пуни везу."})
	}
	return nil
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
