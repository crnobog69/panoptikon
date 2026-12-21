package server

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Account   string // whose name goes on the report
	Devices   []Device
	Locations []Location
	Targets   []Target
	PerDevice bool
	Together  Plan
	Plans     map[string]Plan
	Programs  []string
	Alerts    Alerts
	AutoArgus bool
	AutoIris  bool
}

type Device struct{ ID, Name, Color string }

type Location struct {
	ID, Name         string
	Routers          []string
	ISPName, ISPPing string // empty when Argus finds them out itself
	Customer         string // the user's number with this provider
	Town             string // where the report is signed
}

type Target struct {
	Name, Addr string
	Home       bool
}

type Plan struct {
	Enabled bool
	Every   float64 // hours
	Start   int     // minutes after midnight
	Skip    bool    // wait while Gamemode is on
}

type Alerts struct {
	URL, TokenFile string
	Cooldown       time.Duration
	Messages       map[string]Message
}

type Message struct {
	Enabled  bool
	Priority int
	Above    float64
}

const (
	msgDown    = "no_internet"
	msgLoss    = "packet_loss"
	msgDevice  = "new_device"
	msgAsked   = "speedtest_manual"    // the result of a test somebody started
	msgPlanned = "speedtest_scheduled" // the result of one that came by itself
	msgSpeed   = "speedtest_failed"
	msgOffline = "device_offline"
)

var colors = []string{"blue", "amber", "violet", "pink", "teal"}

func defaultConfig(host string) string {
	return strings.Replace(`{
  "devices": {
    "HOST": { "name": "", "color": "blue" }
  },
  "locations": {},
  "targets": [
    { "name": "Cloudflare", "ping": "1.1.1.1" },
    { "name": "Valve, Беч", "ping": "146.66.155.66", "home": true }
  ],
  "speedtest": {
    "schedule": "together",
    "together": { "enabled": true, "every_hours": 3, "start_at": "00:00", "skip_during_gamemode": true },
    "per_device": {}
  },
  "gamemode": {
    "programs": ["cs2.exe"]
  },
  "alerts": {
    "gotify_url": "",
    "gotify_token_file": "gotify.token",
    "cooldown_minutes": 15,
    "messages": {
      "no_internet": { "enabled": true, "priority": 10 },
      "packet_loss": { "enabled": true, "priority": 8, "above_percent": 2 },
      "new_device": { "enabled": true, "priority": 5 },
      "speedtest_manual": { "enabled": true, "priority": 5 },
      "speedtest_scheduled": { "enabled": true, "priority": 2 },
      "speedtest_failed": { "enabled": true, "priority": 3 },
      "device_offline": { "enabled": false, "priority": 2 }
    }
  },
  "updates": {
    "argus_auto": true,
    "iris_auto": true
  },
  "account": {
    "name": ""
  }
}
`, "HOST", host, 1)
}

var (
	idForm    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	macForm   = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
	clockForm = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)$`)
)

// reader pulls checked values out of one object and complains about fields it does not know.
type reader struct {
	n    *node
	name string
	used []string
	err  error
}

func read(n *node, name string) *reader {
	r := &reader{n: n, name: name}
	if n != nil && n.kind != '{' {
		r.err = n.fail("%s мора бити у витичастим заградама", name)
	}
	return r
}

func (r *reader) take(key string, kind byte, what string) *node {
	r.used = append(r.used, key)
	v := r.n.get(key)
	if r.err != nil || v == nil {
		return nil
	}
	if v.kind != kind {
		r.err = v.fail("%s мора бити %s", key, what)
		return nil
	}
	return v
}

func (r *reader) str(key, def string) string {
	if v := r.take(key, '"', "текст под наводницима"); v != nil {
		return strings.TrimSpace(v.str)
	}
	return def
}

func (r *reader) yes(key string, def bool) bool {
	if v := r.take(key, 'b', "true или false"); v != nil {
		return v.b
	}
	return def
}

func (r *reader) num(key string, def, low, high float64) float64 {
	v := r.take(key, '0', "број")
	if v == nil {
		return def
	}
	f, _ := strconv.ParseFloat(v.str, 64)
	if f < low || f > high {
		r.err = v.fail("%s мора бити од %v до %v", key, low, high)
	}
	return f
}

func (r *reader) list(key string) (out []string) {
	v := r.take(key, '[', "списак у угластим заградама")
	if v == nil {
		return nil
	}
	for _, k := range v.kids {
		if k.kind != '"' {
			r.err = k.fail("%s сме да садржи само текст под наводницима", key)
			return nil
		}
		out = append(out, strings.TrimSpace(k.str))
	}
	return out
}

func (r *reader) sub(key string) *reader {
	return read(r.take(key, '{', "у витичастим заградама"), key)
}

// done reports the first error, or a field that does not belong here.
func (r *reader) done(subs ...*reader) error {
	if r.err != nil {
		return r.err
	}
	for _, s := range subs {
		if err := s.done(); err != nil {
			return err
		}
	}
	if r.n != nil {
		for i, k := range r.n.keys {
			if !slices.Contains(r.used, k) {
				return r.n.kids[i].fail("непознато поље %s", k)
			}
		}
	}
	return nil
}

func readPlan(r *reader) (Plan, error) {
	p := Plan{Enabled: r.yes("enabled", true), Every: r.num("every_hours", 3, 1, 168), Skip: r.yes("skip_during_gamemode", true)}
	at := r.str("start_at", "00:00")
	m := clockForm.FindStringSubmatch(at)
	if err := r.done(); err != nil {
		return p, err
	}
	if m == nil {
		return p, r.n.get("start_at").fail("start_at мора бити време, на пример 07:30")
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	p.Start = h*60 + min
	return p, nil
}

// readConfig checks the whole file. Sections that are missing get their usual values.
func readConfig(root *node) (*Config, error) {
	c := &Config{Plans: map[string]Plan{}}
	if root.kind != '{' {
		return nil, root.fail("датотека мора почети витичастом заградом")
	}
	r := read(root, "config.json")
	r.str("$schema", "")

	acc := r.sub("account")
	c.Account = acc.str("name", "")

	devs := r.take("devices", '{', "у витичастим заградама")
	if devs != nil {
		for i, id := range devs.keys {
			d := read(devs.kids[i], id)
			dev := Device{ID: id, Name: d.str("name", ""), Color: d.str("color", colors[i%len(colors)])}
			if err := d.done(); err != nil {
				return nil, err
			}
			if !idForm.MatchString(id) {
				return nil, devs.kids[i].fail("%q није исправна ознака уређаја: мала слова, бројеви, тачка и цртица", id)
			}
			if !slices.Contains(colors, dev.Color) {
				return nil, devs.kids[i].fail("color мора бити %s", strings.Join(colors, ", "))
			}
			c.Devices = append(c.Devices, dev)
		}
	}

	owner := map[string]string{}
	if locs := r.take("locations", '{', "у витичастим заградама"); locs != nil {
		for i, id := range locs.keys {
			l := read(locs.kids[i], id)
			isp := l.sub("isp")
			loc := Location{ID: id, Name: l.str("name", id), Routers: l.list("routers"), ISPName: isp.str("name", ""), ISPPing: isp.str("ping", ""), Customer: isp.str("customer_number", ""), Town: l.str("town", "")}
			if err := l.done(isp); err != nil {
				return nil, err
			}
			if !idForm.MatchString(id) {
				return nil, locs.kids[i].fail("%q није исправна ознака локације: мала слова, бројеви, тачка и цртица", id)
			}
			if loc.ISPName == "auto" {
				loc.ISPName = ""
			}
			if loc.ISPPing == "auto" {
				loc.ISPPing = ""
			}
			if loc.ISPPing != "" && !is4(loc.ISPPing) {
				return nil, isp.n.get("ping").fail("ping мора бити IPv4 адреса или auto")
			}
			for j, mac := range loc.Routers {
				mac = strings.ReplaceAll(strings.ToLower(mac), "-", ":")
				if !macForm.MatchString(mac) {
					return nil, l.n.get("routers").kids[j].fail("%q није MAC адреса", mac)
				}
				if owner[mac] != "" {
					return nil, l.n.get("routers").kids[j].fail("рутер %s је већ код локације %s", mac, owner[mac])
				}
				owner[mac], loc.Routers[j] = id, mac
			}
			c.Locations = append(c.Locations, loc)
		}
	}

	if ts := r.take("targets", '[', "списак у угластим заградама"); ts != nil {
		for _, k := range ts.kids {
			t := read(k, "targets")
			tg := Target{Name: t.str("name", ""), Addr: t.str("ping", ""), Home: t.yes("home", false)}
			if err := t.done(); err != nil {
				return nil, err
			}
			if !is4(tg.Addr) {
				return nil, k.fail("ping мора бити IPv4 адреса")
			}
			if tg.Name == "" {
				tg.Name = tg.Addr
			}
			if slices.ContainsFunc(c.Targets, func(o Target) bool { return o.Addr == tg.Addr }) {
				return nil, k.fail("циљ %s је уписан два пута", tg.Addr)
			}
			c.Targets = append(c.Targets, tg)
		}
		if len(c.Targets) > 8 {
			return nil, ts.fail("највише 8 циљева")
		}
	}
	if len(c.Targets) == 0 {
		c.Targets = []Target{{Name: "Cloudflare", Addr: "1.1.1.1"}}
	}

	st := r.sub("speedtest")
	mode := st.str("schedule", "together")
	var err error
	if c.Together, err = readPlan(st.sub("together")); err != nil {
		return nil, err
	}
	if per := st.take("per_device", '{', "у витичастим заградама"); per != nil {
		for i, id := range per.keys {
			if c.Plans[id], err = readPlan(read(per.kids[i], id)); err != nil {
				return nil, err
			}
			if devs.get(id) == nil {
				return nil, per.kids[i].fail("уређај %s није у devices", id)
			}
		}
	}
	if err := st.done(); err != nil {
		return nil, err
	}
	if mode != "together" && mode != "per_device" {
		return nil, st.n.get("schedule").fail("schedule мора бити together или per_device")
	}
	c.PerDevice = mode == "per_device"

	gm := r.sub("gamemode")
	c.Programs = gm.list("programs")
	if gm.n.get("programs") == nil {
		c.Programs = []string{"cs2.exe"}
	}

	al := r.sub("alerts")
	c.Alerts = Alerts{URL: strings.TrimRight(al.str("gotify_url", ""), "/"), TokenFile: al.str("gotify_token_file", "gotify.token"),
		Cooldown: time.Duration(al.num("cooldown_minutes", 15, 0, 1440) * float64(time.Minute)), Messages: map[string]Message{}}
	ms := al.sub("messages")
	for k, def := range map[string]Message{msgDown: {true, 10, 0}, msgLoss: {true, 8, 2}, msgDevice: {true, 5, 0}, msgAsked: {true, 5, 0}, msgPlanned: {true, 2, 0}, msgSpeed: {true, 3, 0}, msgOffline: {false, 2, 0}} {
		m := ms.sub(k)
		v := Message{Enabled: m.yes("enabled", def.Enabled), Priority: int(m.num("priority", float64(def.Priority), 0, 10))}
		if k == msgLoss {
			v.Above = m.num("above_percent", def.Above, 0, 100)
		}
		if err := m.done(); err != nil {
			return nil, err
		}
		c.Alerts.Messages[k] = v
	}
	if err := al.done(ms); err != nil {
		return nil, err
	}
	if u := c.Alerts.URL; u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, al.n.get("gotify_url").fail("gotify_url мора почети са http:// или https://")
	}
	if f := c.Alerts.TokenFile; f == "" || f != filepath.Base(f) || strings.ContainsAny(f, `/\`) {
		return nil, al.n.get("gotify_token_file").fail("gotify_token_file мора бити само назив датотеке")
	}

	up := r.sub("updates")
	c.AutoArgus, c.AutoIris = up.yes("argus_auto", true), up.yes("iris_auto", true)
	return c, r.done(acc, gm, up)
}

func is4(s string) bool { a, err := netip.ParseAddr(s); return err == nil && a.Is4() }

func (c *Config) device(id string) *Device {
	for i := range c.Devices {
		if c.Devices[i].ID == id {
			return &c.Devices[i]
		}
	}
	return nil
}

func (c *Config) location(id string) *Location {
	for i := range c.Locations {
		if c.Locations[i].ID == id {
			return &c.Locations[i]
		}
	}
	return nil
}

// at returns the location a router belongs to, or nil for a network without a name.
func (c *Config) at(mac string) *Location {
	for i := range c.Locations {
		if slices.Contains(c.Locations[i].Routers, mac) {
			return &c.Locations[i]
		}
	}
	return nil
}

func (c *Config) plan(id string) Plan {
	if !c.PerDevice {
		return c.Together
	}
	if p, ok := c.Plans[id]; ok {
		return p
	}
	return c.Together // a device without a plan of its own keeps the common one
}

// home is the target the first page shows.
func (c *Config) home() Target {
	for _, t := range c.Targets {
		if t.Home {
			return t
		}
	}
	return c.Targets[len(c.Targets)-1]
}

// configFile keeps config.json and the last version that made sense. People, the web page and
// an AI may all write the file; it is read again whenever it changes.
type configFile struct {
	path string
	mu   sync.Mutex
	text string
	cfg  *Config
	mod  time.Time
	bad  *lineError // why the file on disk is not in use
	good time.Time  // since when cfg applies
}

func openConfig(path, host string) (*configFile, error) {
	f := &configFile{path: path}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, []byte(defaultConfig(host)), 0o644); err != nil {
			return nil, err
		}
	}
	f.load()
	if f.cfg == nil { // unusable at start: run with the usual values and say so
		root, _ := parseJSON(defaultConfig(host))
		f.cfg, _ = readConfig(root)
	}
	return f, nil
}

func check(text string) (*Config, error) {
	root, err := parseJSON(text)
	if err != nil {
		return nil, err
	}
	return readConfig(root)
}

func asLine(err error) *lineError {
	if e, ok := err.(*lineError); ok {
		return e
	}
	return &lineError{0, err.Error()}
}

func (f *configFile) load() (changed bool) {
	st, err := os.Stat(f.path)
	if err != nil {
		f.bad = &lineError{0, "датотека не може да се прочита"}
		return false
	}
	if st.ModTime().Equal(f.mod) {
		return false
	}
	b, err := os.ReadFile(f.path)
	if err != nil {
		return false
	}
	f.mod, f.text = st.ModTime(), string(b)
	c, err := check(f.text)
	if err != nil {
		f.bad = asLine(err)
		return true
	}
	f.cfg, f.bad, f.good = c, nil, time.Now()
	return true
}

func (f *configFile) reload() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.load() }

func (f *configFile) current() *Config { f.mu.Lock(); defer f.mu.Unlock(); return f.cfg }

// save checks and writes a new text. old is the text the change was based on; if somebody
// else wrote the file meanwhile, nothing is saved.
func (f *configFile) save(text string, old *string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	if old != nil && *old != f.text {
		return errConflict
	}
	return f.write(text)
}

func (f *configFile) write(text string) error {
	if _, err := check(text); err != nil {
		return err
	}
	tmp := f.path + ".new"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, f.path); err != nil {
		return err
	}
	f.mod = time.Time{}
	f.load()
	return nil
}

// edit changes the file in place, keeping everything else in it.
func (f *configFile) edit(change func(root *node) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	if f.bad != nil {
		return fmt.Errorf("config.json има грешку. %w", f.bad)
	}
	root, err := parseJSON(f.text)
	if err != nil {
		return err
	}
	if err := change(root); err != nil {
		return err
	}
	return f.write(root.print(0) + "\n")
}

var errConflict = fmt.Errorf("config.json је у међувремену промењен. Освежи страну.")
