// Package client is the part of Iris that keeps running: it measures, keeps what could not
// be sent and talks to Argus over Tailscale.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"panoptikon/shared/agent"
	"panoptikon/shared/probe"
	"panoptikon/shared/update"
	"panoptikon/shared/wire"
)

var Version = "dev"

// tag is only for trying a copy next to the real one: -ldflags "-X panoptikon/iris/client.tag=Proba".
var tag string

const (
	keepUnsent   = 20_000 // slots, a bit over two days
	perReport    = 500
	sendPlaying  = time.Minute     // in Gamemode
	sendCounting = 2 * time.Second // before it turns off, so that stopping it on the page arrives in time
	sendNormal   = wire.Slot * time.Second
)

// ---------- files ----------

// Dir is where Iris keeps its files.
func Dir() string {
	if d := os.Getenv("IRIS_HOME"); d != "" {
		return d
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "Iris"+tag)
}

func load(name string, v any) error {
	b, err := os.ReadFile(filepath.Join(Dir(), name))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func save(name string, v any) error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p := filepath.Join(Dir(), name)
	if err := os.WriteFile(p+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

// Link says where Argus is and proves who we are. Written by "iris connect".
type Link struct {
	Server string `json:"server"`
	Secret string `json:"secret"`
}

// Control is what the user asked for in the tray or the terminal.
type Control struct {
	Gamemode string `json:"gamemode"` // auto, on, off
	Update   bool   `json:"update,omitempty"`
	PowerOff bool   `json:"power_off,omitempty"` // Argus may turn this machine off
	KeepOn   bool   `json:"keep_on,omitempty"`   // stop the countdown
}

// Status is what the running Iris last knew. "iris status" prints it.
type Status struct {
	Time     int64       `json:"time"`
	Version  string      `json:"version"`
	Sent     int64       `json:"sent"`
	Error    string      `json:"error,omitempty"`
	Waiting  int         `json:"waiting"`
	Gamemode bool        `json:"gamemode"`
	Net      wire.Net    `json:"net"`
	Rows     []wire.Row  `json:"rows,omitempty"` // the last ten seconds
	Orders   wire.Orders `json:"orders"`
	OffAt    int64       `json:"off_at,omitempty"`
}

func LoadLink() (l Link, ok bool) { return l, load("link.json", &l) == nil && l.Server != "" }

func LoadControl() Control {
	c := Control{Gamemode: "auto"}
	load("control.json", &c)
	return c
}

func SaveControl(c Control) error { return save("control.json", c) }

func LoadStatus() (s Status, ok bool) { return s, load("status.json", &s) == nil }

// Fresh tells whether Iris is running right now. It writes its status when it reports, which
// is less often in Gamemode.
func (s Status) Fresh() bool {
	limit := 2 * sendNormal
	if s.Gamemode {
		limit = sendPlaying + sendNormal
	}
	return time.Since(time.Unix(s.Time, 0)) < limit
}

func System() string { return runtime.GOOS + "/" + runtime.GOARCH }

func hostname() string { h, _ := os.Hostname(); return h }

// ---------- connecting ----------

var web = &http.Client{Timeout: 15 * time.Second}

// Connect introduces this machine to Argus and waits until somebody confirms it on the web page. asked is
// called once, when Argus has the request.
func Connect(ctx context.Context, text string, asked func(server string)) (name string, err error) {
	code, server, err := wire.ParseCode(text)
	if err != nil {
		return "", err
	}
	b := make([]byte, 32)
	rand.Read(b)
	l := Link{Server: server, Secret: hex.EncodeToString(b)}
	req := wire.Connect{Code: code, Secret: l.Secret, Host: hostname(), OS: System(), Version: Version}
	told, misses := false, 0
	for {
		var r wire.ConnectReply
		err := post(ctx, l, "/api/iris/connect", req, &r)
		switch {
		case err != nil:
			var refused *refusal
			if misses++; errors.As(err, &refused) || misses >= 5 {
				return "", err
			}
		case r.State == "ok":
			return r.Name, save("link.json", l)
		case r.State == "refused":
			return "", errors.New("Argus је одбио овај уређај")
		case !told:
			told = true
			asked(server)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// refusal is an answer from Argus that will not change by asking again.
type refusal struct {
	code int
	text string
}

func (r *refusal) Error() string { return r.text }

func post(ctx context.Context, l Link, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://"+l.Server+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+l.Secret)
	res, err := web.Do(req)
	if err != nil {
		return errors.New("Argus се не јавља. Провери да ли је Tailscale укључен.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		if res.StatusCode >= 500 {
			return fmt.Errorf("Argus је вратио %d", res.StatusCode)
		}
		return &refusal{res.StatusCode, strings.TrimSpace(string(t))}
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

// ---------- running ----------

type Iris struct {
	// Quit is called when a new version has been installed and this one should make room.
	Quit func()

	agent *agent.Agent
	mu    sync.Mutex
	queue []wire.Batch
	trace []wire.Trace
	speed []wire.Speed
	st    Status
	dirty bool
	busy  bool // a speed test is running
	done  bool // it has just ended, so Argus should hear about it
	off   countdown
}

func (i *Iris) Status() Status { i.mu.Lock(); defer i.mu.Unlock(); return i.st }

// Run measures and reports until ctx ends.
func (i *Iris) Run(ctx context.Context) error {
	free, err := lock()
	if err != nil {
		return err
	}
	defer free()
	i.st, _ = LoadStatus()
	i.st.Version, i.st.Error = Version, ""
	load("unsent.json", &i.queue)
	i.agent = agent.New(hostname())
	i.agent.Mode = func() string { return LoadControl().Gamemode }
	i.agent.OnBatch = func(b wire.Batch) {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.st.Rows = b.Rows
		if i.queue = append(i.queue, b); len(i.queue) > keepUnsent {
			i.queue = i.queue[len(i.queue)-keepUnsent:]
		}
		i.dirty = true
	}
	i.agent.OnTrace = func(t wire.Trace) {
		i.mu.Lock()
		defer i.mu.Unlock()
		if i.trace = append(i.trace, t); len(i.trace) > 50 {
			i.trace = i.trace[1:]
		}
	}
	i.apply(i.st.Orders)
	go i.agent.Run(ctx)
	defer i.keep()

	var sent, kept time.Time
	kept = time.Now()
	game := false
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		now := time.Now()
		g := i.agent.Gamemode()
		gap := sendNormal
		if g && i.off.at.IsZero() { // while it counts down, Argus must be able to stop it
			gap = sendPlaying
		}
		counting := !i.off.at.IsZero()
		if i.tick(now) {
			sent = time.Time{}
		}
		if g != game {
			game, sent = g, time.Time{} // Argus should know at once
			lowPriority(g)
		}
		i.mu.Lock()
		done := i.done
		i.done = false
		i.mu.Unlock()
		if done || counting && now.Sub(sent) >= sendCounting || now.Sub(sent) >= gap && now.Second()%wire.Slot >= 3 { // after the slot has closed
			sent = now
			i.report(ctx, g)
		}
		if now.Sub(kept) > 5*time.Minute {
			kept = now
			i.keep()
		}
	}
}

func (i *Iris) apply(o wire.Orders) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(o.Targets) == 0 {
		return
	}
	i.st.Orders = o
	i.agent.Set(o.Targets, o.ISP, o.Programs)
}

// keep writes down what Argus has not received yet.
func (i *Iris) keep() {
	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.dirty {
		return
	}
	if err := save("unsent.json", i.queue); err != nil {
		log.Printf("unsent.json: %v", err)
	}
	i.dirty = false
}

func (i *Iris) report(ctx context.Context, game bool) {
	l, linked := LoadLink()
	for linked && ctx.Err() == nil {
		i.mu.Lock()
		n, nt, ns := min(len(i.queue), perReport), len(i.trace), len(i.speed)
		r := wire.Report{Now: time.Now().Unix(), Version: Version, Host: hostname(), OS: System(), Net: i.agent.Net(), Gamemode: game,
			Batches: i.queue[:n:n], Traces: i.trace[:nt:nt], Speed: i.speed[:ns:ns], Power: i.off.report()}
		i.mu.Unlock()
		var o wire.Orders
		err := post(ctx, l, "/api/iris/report", r, &o)
		i.mu.Lock()
		if i.st.Error = ""; err != nil {
			i.st.Error = err.Error()
			i.mu.Unlock()
			break
		}
		i.queue, i.trace, i.speed = i.queue[n:], i.trace[nt:], i.speed[ns:]
		i.st.Sent, i.dirty, i.off.err = time.Now().Unix(), true, ""
		more := len(i.queue) > 0
		i.mu.Unlock()
		turnOff, keepOn := o.TurnOff, o.KeepOn
		o.TurnOff, o.KeepOn = false, false // these count once and are never kept
		i.apply(o)
		i.power(turnOff, keepOn)
		i.obey(ctx, l, o, game)
		if !more {
			break
		}
	}
	i.mu.Lock()
	i.st.Time, i.st.Waiting, i.st.Gamemode, i.st.Net = time.Now().Unix(), len(i.queue), game, i.agent.Net()
	i.st.OffAt = i.off.until()
	st := i.st
	i.mu.Unlock()
	save("status.json", st)
}

func (i *Iris) obey(ctx context.Context, l Link, o wire.Orders, game bool) {
	if o.Speed != "" {
		i.mu.Lock()
		start := !i.busy
		i.busy = true
		i.mu.Unlock()
		if start {
			go i.measure(ctx, l, o.Speed, game)
		}
	}
	c := LoadControl()
	if game || !o.Update && !c.Update {
		return
	}
	if c.Update {
		c.Update = false
		SaveControl(c)
	}
	if !update.Newer(o.Version, Version) {
		return
	}
	i.keep()
	if err := install(ctx, l, o.Version); err != nil {
		log.Printf("update: %v", err)
		i.mu.Lock()
		i.st.Error = "Ажурирање није успело: " + err.Error()
		i.mu.Unlock()
		return
	}
	i.Quit()
}

func (i *Iris) measure(ctx context.Context, l Link, id string, game bool) {
	// the page follows the test; a slow answer only makes it skip a step
	live := make(chan wire.Live, 1)
	defer close(live)
	go func() {
		for x := range live {
			post(ctx, l, "/api/iris/speed", x, &struct{}{})
		}
	}()
	show := func(x wire.Live) {
		x.ID = id
		select {
		case <-live: // not sent yet, and already old
		default:
		}
		live <- x
	}
	out := wire.Speed{ID: id, T: time.Now().Unix(), Router: i.agent.Net().Router}
	if game {
		out.Error = "Gamemode је укључен"
	} else if r, err := probe.SpeedTest(ctx, show); err != nil {
		out.Error = err.Error()
	} else {
		out.Down, out.Up, out.Ping, out.PingDown, out.PingUp = r.Down, r.Up, r.Ping, r.PingDown, r.PingUp
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.speed, i.busy, i.done = append(i.speed, out), false, true
}

// fetch downloads one of the files Argus carries and checks it.
func fetch(ctx context.Context, l Link, name string) (path string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+l.Server+"/iris/"+name, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", errors.New("Argus се не јавља")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("Argus је вратио %d", res.StatusCode)
	}
	dir := filepath.Join(Dir(), "update")
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path = filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, 200<<20))
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	return path, update.Verify(path, name, res.Header.Get("X-Sha256")+" "+name)
}
