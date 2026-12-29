// Package server is Argus: it keeps the measurements, decides what is worth a mention and
// serves the web page.
package server

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"panoptikon/shared/agent"
	"panoptikon/shared/wire"
)

type Options struct {
	Data    string // folder with argus.db, config.json and the tokens
	Iris    string // folder with the Iris installers
	Version string
	Repo    string
	Port    int
	Restart func()
}

type Server struct {
	opt    Options
	st     *store
	cfg    *configFile
	alerts *alerter
	upd    *updater
	agent  *agent.Agent
	self   int64
	selfID string

	mu    sync.Mutex // jobs, full, want, power
	jobs  []*job
	full  []span
	want  map[int64]bool // devices told to update by hand
	power power

	login loginGuard

	in    sync.Mutex // one batch at a time
	watch map[int64]*watcher
	told  map[int64]string // the last event of a device that was announced
	gone  map[string]bool
}

func New(o Options) (*Server, error) {
	if err := os.MkdirAll(o.Data, 0o755); err != nil {
		return nil, err
	}
	st, err := openStore(filepath.Join(o.Data, "argus.db"))
	if err != nil {
		return nil, fmt.Errorf("argus.db: %w", err)
	}
	s := &Server{opt: o, st: st, want: map[int64]bool{}, watch: map[int64]*watcher{}, told: map[int64]string{}, gone: map[string]bool{}}
	host, _ := os.Hostname()
	if s.selfID = st.get("self"); s.selfID == "" {
		s.selfID = slug(host, "argus")
		st.put("self", s.selfID)
	}
	if s.cfg, err = openConfig(filepath.Join(o.Data, "config.json"), s.selfID); err != nil {
		return nil, err
	}
	if s.self, err = st.device(s.selfID); err != nil {
		return nil, err
	}
	s.alerts = &alerter{dir: o.Data, cfg: s.cfg.current, sent: map[string]time.Time{}}
	s.upd = &updater{dir: o.Data, own: o.Version, repo: o.Repo, Restart: o.Restart}
	s.agent = agent.New(s.selfID)
	s.agent.Mode = func() string { return "off" }
	s.agent.OnBatch = func(b wire.Batch) {
		s.st.see(s.self, s.selfID, runtime.GOOS+"/"+runtime.GOARCH, o.Version, "", s.agent.Net(), false)
		s.take(s.self, s.selfID, b)
	}
	s.agent.OnTrace = func(t wire.Trace) { s.trace(s.self, t) }
	s.apply()
	return s, nil
}

// apply hands the config to Argus's own measuring.
func (s *Server) apply() {
	c := s.cfg.current()
	s.agent.Set(c.wireTargets(), s.ispFor(s.agent.Net().Router), nil)
}

func (c *Config) wireTargets() (out []wire.Target) {
	for _, t := range c.Targets {
		out = append(out, wire.Target{Key: t.Addr, Addr: t.Addr, Name: t.Name})
	}
	return out
}

func (s *Server) ispFor(mac string) string {
	if l := s.cfg.current().at(mac); l != nil {
		return l.ISPPing
	}
	return ""
}

func (s *Server) Run(ctx context.Context) error {
	go s.agent.Run(ctx)
	go s.speedLoop(ctx)
	go s.upd.loop(ctx, func() bool { return s.cfg.current().AutoArgus }, s.quiet)
	go func() {
		t, n := time.NewTicker(2*time.Second), 0
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if s.cfg.reload() {
				if e := s.cfg.problem(); e != nil {
					log.Printf("config.json: %v", e)
				}
			}
			s.apply()
			if n%30 == 0 {
				s.offline()
			}
			if n%1800 == 0 {
				s.st.clean()
			}
			n++
		}
	}()
	h := &http.Server{Addr: fmt.Sprintf(":%d", s.opt.Port), Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		c, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		h.Shutdown(c)
	}()
	log.Printf("Argus %s listens on port %d", s.opt.Version, s.opt.Port)
	err := h.ListenAndServe()
	if err == http.ErrServerClosed {
		err = nil
	}
	s.st.db.Close()
	return err
}

// quiet tells whether a restart would interrupt nothing: no speed test and no open event.
func (s *Server) quiet() bool {
	s.mu.Lock()
	busy := len(s.jobs) > 0
	s.mu.Unlock()
	var open int
	s.st.db.QueryRow(`SELECT COUNT(*) FROM event WHERE open=1`).Scan(&open)
	return !busy && open == 0
}

func (f *configFile) problem() *lineError { f.mu.Lock(); defer f.mu.Unlock(); return f.bad }

type deviceInfo struct {
	n                         int64
	id, host, os, version, ip string
	link                      string
	router                    int64
	game                      bool
	last                      int64
}

// online: Iris reports every ten seconds, and once a minute while a game runs.
func (d deviceInfo) online() bool {
	limit := int64(45)
	if d.game {
		limit = 150
	}
	return time.Now().Unix()-d.last <= limit
}

func (s *Server) devices() map[string]deviceInfo {
	out := map[string]deviceInfo{}
	rows, err := s.st.db.Query(`SELECT n,id,host,os,version,ip,link,router,game,last FROM device`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d deviceInfo
		if rows.Scan(&d.n, &d.id, &d.host, &d.os, &d.version, &d.ip, &d.link, &d.router, &d.game, &d.last) == nil {
			out[d.id] = d
		}
	}
	return out
}

func (s *Server) live(id string) (deviceInfo, bool) {
	d, ok := s.devices()[id]
	return d, ok && d.online()
}

// playing tells whether anyone behind this router has Gamemode on.
func (s *Server) playing(router int64) bool {
	for _, d := range s.devices() {
		if d.router == router && d.game && d.online() {
			return true
		}
	}
	return false
}

func (s *Server) nameOf(id string) string {
	if d := s.cfg.current().device(id); d != nil && d.Name != "" {
		return d.Name
	}
	return id
}

// take stores a batch and lets the event watcher see it.
func (s *Server) take(dev int64, id string, b wire.Batch) {
	s.in.Lock()
	defer s.in.Unlock()
	if cleared(s.st.wiped(), b.T) {
		return
	}
	w := s.watch[dev]
	if w == nil {
		w = s.st.watcher(dev)
		s.watch[dev] = w
	}
	if err := s.st.add(dev, b); err != nil {
		if err != errOldBatch {
			log.Printf("%s: %v", id, err)
		}
		return
	}
	router, err := s.st.router(b.Router)
	if err != nil {
		return
	}
	s.mu.Lock()
	busy := s.speedAt(router, b.T)
	s.mu.Unlock()
	was := w.open
	e, _ := s.st.next(w, b, busy)
	if e == nil {
		e = was
	}
	if e != nil && time.Now().Unix()-b.T < 600 {
		s.announce(id, e, w.open == nil)
	}
}

func (s *Server) announce(id string, e *event, over bool) {
	kind := msgLoss
	if e.down && e.place != placeLAN {
		kind = msgDown
	}
	mark := fmt.Sprint(e.n, kind)
	if s.told[e.dev] == mark || kind == msgLoss && (strings.HasPrefix(s.told[e.dev], fmt.Sprint(e.n, "")+msgDown) || e.isJump() || e.loss < s.cfg.current().Alerts.Messages[msgLoss].Above || !over && e.b-e.a < 30) {
		return
	}
	s.told[e.dev] = mark
	mac := s.mac(e.router)
	title := "Нема интернета"
	if kind == msgLoss {
		title = "Губитак " + decimal(e.loss, 1) + " %"
	}
	s.alerts.send(kind, title, fmt.Sprintf("%s, %s, од %s: %s", s.nameOf(id), s.placeName(mac), time.Unix(e.a, 0).Format("15:04"), lower(s.whereText(e.place, false, mac))))
}

func (s *Server) offline() {
	c := s.cfg.current()
	all := s.devices()
	for _, d := range c.Devices {
		i, ok := all[d.ID]
		if !ok || i.n == s.self || i.last == 0 {
			continue
		}
		away := time.Now().Unix()-i.last > 300
		if was, known := s.gone[d.ID]; known && away && !was {
			s.alerts.send(msgOffline, s.nameOf(d.ID)+" се не јавља", "Последњи подаци у "+time.Unix(i.last, 0).Format("15:04")+".")
		}
		s.gone[d.ID] = away
	}
}

func (s *Server) trace(dev int64, t wire.Trace) {
	if len(t.Text) > 16<<10 || len(t.Tool) > 20 || cleared(s.st.wiped(), t.T) {
		return
	}
	router, err := s.st.router(t.Router)
	if err != nil {
		return
	}
	s.st.db.Exec(`INSERT OR IGNORE INTO trace(dev,router,t,tool,text) VALUES(?,?,?,?,?)`, dev, router, t.T, t.Tool, t.Text)
}

func (s *Server) mac(router int64) (mac string) {
	s.st.db.QueryRow(`SELECT mac FROM router WHERE n=?`, router).Scan(&mac)
	return mac
}

const unknownNet = "Непозната мрежа"

func (s *Server) placeName(mac string) string {
	if l := s.cfg.current().at(mac); l != nil {
		return l.Name
	}
	return unknownNet
}

// ispName is the provider's name: the user's own when given, else what the internet says.
func (s *Server) ispName(mac string) (name string) {
	if l := s.cfg.current().at(mac); l != nil && l.ISPName != "" {
		return l.ISPName
	}
	s.st.db.QueryRow(`SELECT org FROM router WHERE mac=?`, mac).Scan(&name)
	return name
}

func (s *Server) whereText(place string, down bool, mac string) string {
	switch {
	case place == placeLAN:
		return "Између уређаја и рутера"
	case down:
		return "Нема интернета"
	case place == placeFull:
		return "Загушено слање"
	case place == placePing:
		return "Висок пинг"
	case place == placeISP:
		if n := s.ispName(mac); n != "" {
			return "Провајдер, " + n
		}
		return "Провајдер"
	}
	return s.targetName(strings.TrimPrefix(place, placeOne), mac)
}

func (s *Server) targetName(key, mac string) string {
	switch key {
	case wire.KeyRouter:
		return "Рутер"
	case wire.KeyISP:
		if n := s.ispName(mac); n != "" {
			return "Провајдер, " + n
		}
		return "Провајдер"
	}
	for _, t := range s.cfg.current().Targets {
		if t.Addr == key {
			return t.Name
		}
	}
	return key
}

func decimal(v float64, digits int) string {
	return strings.Replace(fmt.Sprintf("%.*f", digits, v), ".", ",", 1)
}

func lower(s string) string {
	r := []rune(s)
	if len(r) > 1 {
		r[0] = []rune(strings.ToLower(string(r[0])))[0]
	}
	return string(r)
}

var latin = strings.NewReplacer("а", "a", "б", "b", "в", "v", "г", "g", "д", "d", "ђ", "dj", "е", "e", "ж", "z", "з", "z", "и", "i", "ј", "j", "к", "k", "л", "l", "љ", "lj", "м", "m",
	"н", "n", "њ", "nj", "о", "o", "п", "p", "р", "r", "с", "s", "т", "t", "ћ", "c", "у", "u", "ф", "f", "х", "h", "ц", "c", "ч", "c", "џ", "dz", "ш", "s", "đ", "dj", "ž", "z", "ć", "c", "č", "c", "š", "s")
var notID = regexp.MustCompile(`[^a-z0-9]+`)

// slug makes an id for config.json out of a name.
func slug(name, def string) string {
	s := strings.Trim(notID.ReplaceAllString(latin.Replace(strings.ToLower(name)), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		return def
	}
	return s
}

// tailscale finds this machine's own Tailscale address.
func tailscale() string {
	found := ""
	list, _ := net.Interfaces()
	for _, i := range list {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil || !p.Addr().Is4() || !wire.OnTailscale(p.Addr()) {
				continue
			}
			if strings.HasPrefix(strings.ToLower(i.Name), "tailscale") {
				return p.Addr().String()
			}
			if p.Bits() == 32 {
				found = p.Addr().String()
			}
		}
	}
	return found
}
