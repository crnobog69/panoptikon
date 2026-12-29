package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"panoptikon/argus/web"
	"panoptikon/shared/update"
	"panoptikon/shared/wire"
)

type M = map[string]any

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func complain(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	out := M{"error": err.Error()}
	var l *lineError
	if errors.As(err, &l) {
		out["line"] = l.Line
	}
	json.NewEncoder(w).Encode(out)
}

// api wraps a handler that returns something to send or an error to show.
func api(f func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		v, err := f(r)
		if err != nil {
			code := 400
			if err == errConflict {
				code = 409
			}
			complain(w, code, err)
			return
		}
		reply(w, v)
	}
}

func input(r *http.Request, v any) error {
	if json.NewDecoder(r.Body).Decode(v) != nil {
		return errors.New("захтев није исправан")
	}
	return nil
}

func (s *Server) handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		if err := s.st.db.Ping(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Write([]byte("ok"))
	})
	for path, f := range map[string]func(*http.Request) (any, error){
		"GET /api/state":           s.apiState,
		"GET /api/home":            s.apiHome,
		"GET /api/ping":            s.apiPing,
		"GET /api/events":          s.apiEvents,
		"GET /api/event":           s.apiEvent,
		"GET /api/speed":           s.apiSpeed,
		"POST /api/speed":          s.apiSpeedRun,
		"GET /api/speed/live":      s.apiSpeedLive,
		"GET /api/traffic":         s.apiTraffic,
		"GET /api/config":          s.apiConfig,
		"PUT /api/config":          s.apiConfigSave,
		"POST /api/config/edit":    s.apiConfigEdit,
		"POST /api/location":       s.apiLocation,
		"POST /api/enroll":         s.apiEnroll,
		"GET /api/enroll":          s.apiEnrollState,
		"POST /api/enroll/confirm": s.apiConfirm,
		"POST /api/device/remove":  s.apiRemove,
		"POST /api/gotify/token":   s.apiToken,
		"POST /api/gotify/test":    s.apiTest,
		"POST /api/update":         s.apiUpdate,
		"POST /api/signature":      s.apiSignature,
		"POST /api/power":          s.apiPower,
		"POST /api/data":           s.apiData,
		"POST /api/data/wipe":      s.apiWipe,
	} {
		m.HandleFunc(path, api(f))
	}
	m.HandleFunc("GET /api/signature", s.signaturePNG)
	m.HandleFunc("GET /iris/{name}", s.irisFile)
	m.HandleFunc("GET /iris/windows/{code}", s.installScript(installWindows, "iris-setup.exe", `Write-Host '{{text}}' -ForegroundColor Red`))
	m.HandleFunc("GET /iris/linux/{code}", s.installScript(installLinux, "iris-linux.tar.gz", `echo '{{text}}' >&2; exit 1`))
	m.HandleFunc("POST /api/iris/connect", s.irisConnect)
	m.HandleFunc("POST /api/iris/report", s.irisReport)
	m.HandleFunc("POST /api/iris/speed", s.irisSpeed)
	s.exportRoutes(m)
	s.loginRoutes(m)
	m.HandleFunc("GET /", s.page)

	cross := http.NewCrossOriginProtection()
	cross.AddInsecureBypassPattern("/api/iris/")
	return guard(cross.Handler(s.needLogin(m)))
}

var startID = strconv.FormatInt(time.Now().Unix(), 36)

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-src blob:; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-cache")
	p := strings.TrimPrefix(r.URL.Path, "/")
	if f, err := fs.Stat(web.Files, p); p == "" || err != nil || f.IsDir() {
		if strings.HasPrefix(p, "api/") {
			complain(w, 404, errors.New("нема те адресе"))
			return
		}
		p = "index.html"
	}
	if strings.HasPrefix(p, "fonts/") {
		w.Header().Set("Cache-Control", "max-age=31536000, immutable")
	} else {
		w.Header().Set("ETag", `"`+s.opt.Version+"-"+startID+`"`)
	}
	http.ServeFileFS(w, r, web.Files, p)
}

// guard answers only on private networks and only under names that belong to this machine,
// so a page somewhere on the internet cannot reach Argus through the user's own browser.
func guard(next http.Handler) http.Handler {
	extra := strings.Fields(strings.ReplaceAll(os.Getenv("ARGUS_HOSTS"), ",", " "))
	home := []string{".ts.net", ".local", ".lan", ".home.arpa", ".localhost"}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || wire.OnTailscale(ip)) {
			http.Error(w, "Argus ради само у кућној мрежи и преко Tailscale-а.", 403)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/iris/") && !wire.OnTailscale(ip) && !ip.IsLoopback() {
			http.Error(w, "Iris се повезује само преко Tailscale-а.", 403)
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		_, err := netip.ParseAddr(host)
		if err != nil && strings.Contains(host, ".") && !slices.Contains(extra, host) &&
			!slices.ContainsFunc(home, func(x string) bool { return strings.HasSuffix(host, x) }) {
			http.Error(w, "Непознат назив сервера. Додај га у ARGUS_HOSTS.", 421)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// ---------- what every page needs ----------

type routerInfo struct {
	N                           int64
	MAC, Gateway, ASN, Org, Hop string
	Last                        int64
}

func (s *Server) routers() (out []routerInfo) {
	rows, err := s.st.db.Query(`SELECT n,mac,gateway,asn,org,hop,last FROM router ORDER BY n`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var x routerInfo
		if rows.Scan(&x.N, &x.MAC, &x.Gateway, &x.ASN, &x.Org, &x.Hop, &x.Last) == nil {
			out = append(out, x)
		}
	}
	return out
}

// site is a location as the pages see it: a named one from the config, or a router nobody
// has named yet.
type site struct {
	ID, Name string
	Known    bool
	Routers  []routerInfo
}

func (s *Server) sites() (out []site) {
	c := s.cfg.current()
	all := s.routers()
	for _, l := range c.Locations {
		x := site{ID: l.ID, Name: l.Name, Known: true}
		for _, r := range all {
			if slices.Contains(l.Routers, r.MAC) {
				x.Routers = append(x.Routers, r)
			}
		}
		out = append(out, x)
	}
	for _, r := range all {
		if c.at(r.MAC) == nil {
			out = append(out, site{ID: "ruter-" + strconv.FormatInt(r.N, 10), Name: unknownNet, Routers: []routerInfo{r}})
		}
	}
	return out
}

func (x site) numbers() (out []int64) {
	for _, r := range x.Routers {
		out = append(out, r.N)
	}
	return out
}

// newest is the router this location was last seen behind.
func (x site) newest() (r routerInfo) {
	for _, y := range x.Routers {
		if y.Last >= r.Last {
			r = y
		}
	}
	return r
}

func siteOf(sites []site, router int64) *site {
	for i := range sites {
		if slices.Contains(sites[i].numbers(), router) {
			return &sites[i]
		}
	}
	return nil
}

// pick finds a location by id; without an id it is the one where Argus is.
func (s *Server) pick(id string) (site, error) {
	all := s.sites()
	for _, x := range all {
		if x.ID == id {
			return x, nil
		}
	}
	if id == "" && len(all) > 0 {
		if x := siteOf(all, s.devices()[s.selfID].router); x != nil {
			return *x, nil
		}
		return all[0], nil
	}
	return site{}, errors.New("нема те локације")
}

func (s *Server) apiState(r *http.Request) (any, error) {
	c, all, sites := s.cfg.current(), s.devices(), s.sites()
	devs, places := []M{}, []M{}
	login, account := s.readLogin()
	powers := s.powerRows()
	for _, d := range c.Devices {
		i, known := all[d.ID]
		x := M{"id": d.ID, "name": d.Name, "color": d.Color, "argus": d.ID == s.selfID, "online": known && i.online(), "last": i.last, "game": i.game && i.online(),
			"version": i.version, "wifi": i.link == "wifi", "outdated": known && d.ID != s.selfID && update.Newer(s.opt.Version, i.version)}
		if known {
			v := s.powerOf(i, all[s.selfID], powers[i.n], account)
			x["power"], x["powerError"], x["powerLeft"] = v.state, v.failed, v.left.Milliseconds()
		}
		if l := siteOf(sites, i.router); l != nil {
			x["loc"], x["locName"], x["known"], x["router"] = l.ID, l.Name, l.Known, s.mac(i.router)
		}
		devs = append(devs, x)
	}
	for _, l := range sites {
		n := l.newest()
		x := M{"id": l.ID, "name": l.Name, "known": l.Known, "seen": len(l.Routers) > 0, "asn": n.ASN, "org": n.Org, "hop": n.Hop, "mac": n.MAC}
		if k := c.location(l.ID); k != nil {
			x["routers"], x["ispName"], x["ispPing"] = k.Routers, k.ISPName, k.ISPPing
		}
		places = append(places, x)
	}
	targets := []M{}
	for _, t := range c.Targets {
		targets = append(targets, M{"name": t.Name, "ping": t.Addr, "home": t.Addr == c.home().Addr})
	}
	waiting := []M{}
	if rows, err := s.st.db.Query(`SELECT code,name,host,ip FROM enroll WHERE state='waiting'`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var code, name, host, ip string
			if rows.Scan(&code, &name, &host, &ip) == nil {
				waiting = append(waiting, M{"code": code, "name": name, "host": host, "ip": ip})
			}
		}
	}
	latest, checked, fail, working := s.upd.state()
	out := M{"account": M{"exists": account, "user": login.User}, "now": time.Now().Unix(), "version": s.opt.Version, "server": tailscale(), "port": s.opt.Port, "devices": devs, "locations": places, "targets": targets, "waiting": waiting,
		"gotify": M{"ready": s.alerts.ready(), "token": s.alerts.token() != "", "problem": s.alerts.problem()},
		"update": M{"latest": latest, "newer": update.Newer(latest, s.opt.Version), "checked": stamp(checked), "problem": fail, "working": working, "bad": update.Bad(s.opt.Data)}}
	if e := s.cfg.problem(); e != nil {
		out["configError"] = M{"line": e.Line, "msg": e.Msg, "since": stamp(s.cfg.since())}
	}
	return out, nil
}

func (f *configFile) since() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.good }

func stamp(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}
