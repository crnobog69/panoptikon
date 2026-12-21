package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"strconv"
	"time"

	"panoptikon/shared/probe"
	"panoptikon/shared/wire"
)

const (
	speedLate   = 10 * time.Minute // a test missed by more than this waits for the next turn
	speedAnswer = 3 * time.Minute  // how long Iris may take
)

// job is one speed test that waits or runs. Devices behind the same router take turns, so
// they do not spoil each other's numbers.
type job struct {
	dev     int64
	id      string // device id
	ticket  string
	router  int64
	started time.Time
	sent    bool // Iris has been told
	asked   bool // somebody pressed the button, it did not come by itself
	live    wire.Live
}

// due is the latest moment at or before now when the plan wanted a test; next is the one after.
func (p Plan) due(now time.Time) (last, next time.Time) {
	y, m, d := now.Date()
	start := time.Date(y, m, d, p.Start/60, p.Start%60, 0, 0, now.Location())
	step := time.Duration(p.Every * float64(time.Hour))
	for start.After(now) {
		start = start.Add(-step)
	}
	n := now.Sub(start) / step
	last = start.Add(n * step)
	return last, last.Add(step)
}

func (s *Server) speedLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.plan(now)
			s.turn(now)
		}
	}
}

// plan queues the tests whose time has come.
func (s *Server) plan(now time.Time) {
	c := s.cfg.current()
	for _, d := range c.Devices {
		p := c.plan(d.ID)
		if !p.Enabled || p.Every <= 0 {
			continue
		}
		last, _ := p.due(now)
		key := "speed:" + d.ID
		done, err := strconv.ParseInt(s.st.get(key), 10, 64)
		if err == nil && done >= last.Unix() {
			continue
		}
		s.st.put(key, strconv.FormatInt(last.Unix(), 10))
		if err != nil || now.Sub(last) > speedLate {
			continue
		}
		info, ok := s.live(d.ID)
		if !ok {
			continue // the device is off; there is nothing to measure
		}
		if p.Skip && s.playing(info.router) {
			s.st.db.Exec(`INSERT INTO speed(dev,router,t,state,note) VALUES(?,?,?,'skip','gamemode')`, info.n, info.router, last.Unix())
			continue
		}
		s.enqueue(info, false)
	}
}

func (s *Server) enqueue(d deviceInfo, asked bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.dev == d.n {
			j.asked = j.asked || asked
			return false
		}
	}
	s.jobs = append(s.jobs, &job{dev: d.n, id: d.id, router: d.router, ticket: rand.Text(), asked: asked})
	return true
}

// turn starts the next test behind every router where none runs.
func (s *Server) turn(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	running := map[int64]bool{}
	keep := s.jobs[:0]
	for _, j := range s.jobs {
		if !j.started.IsZero() && now.Sub(j.started) > speedAnswer {
			go s.speedSave(j.dev, j.asked, wire.Speed{ID: j.ticket, T: j.started.Unix(), Error: "Iris није послао резултат"})
			s.busy(j.router, j.started, now)
			continue
		}
		if !j.started.IsZero() {
			running[j.router] = true
		}
		keep = append(keep, j)
	}
	s.jobs = keep
	for _, j := range s.jobs {
		if !j.started.IsZero() || running[j.router] {
			continue
		}
		running[j.router], j.started = true, now
		if j.dev != s.self {
			continue // goes out with the next answer to Iris
		}
		go func() {
			start := time.Now()
			r, err := probe.SpeedTest(context.Background(), func(l wire.Live) { s.speedLive(j.dev, j.ticket, l) })
			out := wire.Speed{ID: j.ticket, T: start.Unix(), Down: r.Down, Up: r.Up, Ping: r.Ping, PingDown: r.PingDown, PingUp: r.PingUp}
			if err != nil {
				out.Error = err.Error()
			}
			s.speedDone(j.dev, out)
		}()
	}
}

// speedLive keeps the latest word from a running test.
func (s *Server) speedLive(dev int64, ticket string, l wire.Live) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.dev == dev && j.ticket == ticket {
			l.ID = ""
			j.live = l
		}
	}
}

type span struct {
	router int64
	a, b   int64
}

func (s *Server) busy(router int64, from, to time.Time) {
	s.full = append(s.full, span{router, from.Unix(), to.Unix()})
	if len(s.full) > 200 {
		s.full = s.full[100:]
	}
}

// speedAt tells whether a speed test was filling the line behind this router around a slot.
// s.mu is held.
func (s *Server) speedAt(router, t int64) bool {
	for _, j := range s.jobs {
		if j.router == router && !j.started.IsZero() && t+wire.Slot >= j.started.Unix() {
			return true
		}
	}
	for _, x := range s.full {
		if x.router == router && t+wire.Slot >= x.a && t <= x.b {
			return true
		}
	}
	var n int
	s.st.db.QueryRow(`SELECT COUNT(*) FROM speed WHERE router=? AND state<>'skip' AND t BETWEEN ? AND ?`, router, t-40, t+wire.Slot).Scan(&n)
	return n > 0
}

func (s *Server) speedDone(dev int64, r wire.Speed) {
	s.mu.Lock()
	var j *job
	for i, x := range s.jobs {
		if x.dev == dev && x.ticket == r.ID {
			j = x
			s.jobs = append(s.jobs[:i:i], s.jobs[i+1:]...)
			break
		}
	}
	asked := false
	if j != nil {
		asked = j.asked
		s.busy(j.router, j.started, time.Now())
	}
	s.mu.Unlock()
	if j == nil && r.Error == "" {
		return // an answer nobody waits for any more
	}
	s.speedSave(dev, asked, r)
}

// speedSave writes the result down and tells the user.
func (s *Server) speedSave(dev int64, asked bool, r wire.Speed) {
	var router int64
	var id string
	s.st.db.QueryRow(`SELECT router,id FROM device WHERE n=?`, dev).Scan(&router, &id)
	if r.Router != "" {
		if n, err := s.st.router(r.Router); err == nil {
			router = n
		}
	}
	state := "ok"
	if r.Error != "" {
		state = "fail"
	}
	if cleared(s.st.wiped(), r.T) {
		return
	}
	if _, err := s.st.db.Exec(`INSERT INTO speed(dev,router,t,state,note,down,up,ping,ping_down,ping_up) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		dev, router, r.T, state, r.Error, r.Down, r.Up, r.Ping, r.PingDown, r.PingUp); err != nil {
		log.Printf("speed: %v", err)
	}
	switch {
	case state == "fail" && asked:
		s.alerts.tell(msgSpeed, "Speedtest није успео", fmt.Sprintf("%s: %s", s.nameOf(id), r.Error))
	case state == "fail":
		s.alerts.send(msgSpeed, "Speedtest није успео", fmt.Sprintf("%s: %s", s.nameOf(id), r.Error))
	default:
		kind := msgPlanned
		if asked {
			kind = msgAsked
		}
		s.alerts.tell(kind, "Speedtest, "+s.nameOf(id), fmt.Sprintf("Преузимање %s Mbit/s\nСлање %s Mbit/s\nПинг %s ms", brief(r.Down), brief(r.Up), brief(r.Ping)))
	}
}

// brief is a number as the page writes it: a decimal only when it is small.
func brief(f float64) string {
	if f >= 10 {
		return decimal(f, 0)
	}
	return decimal(f, 1)
}
