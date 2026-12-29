package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"panoptikon/shared/update"
	"panoptikon/shared/wire"
)

const codeLife = 15 * time.Minute

func hashOf(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func clientIP(r *http.Request) netip.Addr {
	p, _ := netip.ParseAddrPort(r.RemoteAddr)
	return p.Addr().Unmap()
}

func body(w http.ResponseWriter, r *http.Request, max int64, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	if err := d.Decode(v); err != nil {
		return errors.New("захтев није исправан")
	}
	return nil
}

func short(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// newCode opens a place for one new device. The code is the date and time, easy to type and
// easy to guess, so the device is let in only after a confirmation on the web page.
func (s *Server) newCode(name string) (code string, err error) {
	s.st.db.Exec(`DELETE FROM enroll WHERE state='new' AND created < ?`, time.Now().Add(-codeLife).Unix())
	for t, i := time.Now(), 0; i < 60; t, i = t.Add(time.Minute), i+1 {
		code = t.Format("20060102-1504")
		r, err := s.st.db.Exec(`INSERT OR IGNORE INTO enroll(code,name,created,state) VALUES(?,?,?,'new')`, code, name, time.Now().Unix())
		if err != nil {
			return "", err
		}
		if n, _ := r.RowsAffected(); n == 1 {
			return code, nil
		}
	}
	return "", errors.New("превише започетих додавања")
}

func (s *Server) irisConnect(w http.ResponseWriter, r *http.Request) {
	var c wire.Connect
	if err := body(w, r, 4<<10, &c); err != nil || len(c.Secret) < 32 || len(c.Secret) > 128 {
		http.Error(w, "захтев није исправан", 400)
		return
	}
	var name, state, secret string
	var created int64
	if err := s.st.db.QueryRow(`SELECT name,state,secret,created FROM enroll WHERE code=?`, c.Code).Scan(&name, &state, &secret, &created); err != nil {
		http.Error(w, "овај код не постоји", 404)
		return
	}
	h := hashOf(c.Secret)
	switch {
	case state != "new" && secret != h:
		http.Error(w, "овај код је већ искоришћен", 409)
		return
	case state == "new" && time.Since(time.Unix(created, 0)) > codeLife:
		http.Error(w, "код је истекао, направи нов на страни Додај уређај", 410)
		return
	case state == "new":
		res, err := s.st.db.Exec(`UPDATE enroll SET state='waiting',secret=?,host=?,os=?,ip=?,version=? WHERE code=? AND state='new'`,
			h, short(c.Host, 60), short(c.OS, 40), clientIP(r).String(), short(c.Version, 20), c.Code)
		if n := int64(0); err == nil {
			if n, _ = res.RowsAffected(); n == 1 {
				s.alerts.tell(msgDevice, "Нов уређај чека потврду", short(c.Host, 60)+", "+clientIP(r).String())
			}
		}
		state = "waiting"
	}
	reply(w, wire.ConnectReply{State: state, Name: name})
}

// confirm lets a waiting device in, or turns it away.
func (s *Server) confirm(code string, yes bool) error {
	var name, secret, host, osName, ip, version, state string
	if err := s.st.db.QueryRow(`SELECT name,secret,host,os,ip,version,state FROM enroll WHERE code=?`, code).Scan(&name, &secret, &host, &osName, &ip, &version, &state); err != nil || state != "waiting" {
		return errors.New("овај уређај више не чека потврду")
	}
	if !yes {
		_, err := s.st.db.Exec(`UPDATE enroll SET state='refused' WHERE code=?`, code)
		return err
	}
	all := s.devices()
	id := ""
	err := s.cfg.edit(func(root *node) error {
		devs := root.get("devices")
		if devs == nil {
			devs = object()
			root.set("devices", devs)
		}
		id = slug(host, "uredjaj")
		// The same computer installed again keeps its history; another one with the same
		// name gets a number.
		for base, i := id, 2; ; i++ {
			d, known := all[id]
			if id != s.selfID && (!known || d.host == host && d.os == osName && !d.online()) {
				break
			}
			id = base + "-" + strconv.Itoa(i)
		}
		if d := devs.get(id); d != nil {
			d.set("name", text(name))
			return nil
		}
		used := []string{}
		for _, k := range devs.kids {
			if c := k.get("color"); c != nil {
				used = append(used, c.str)
			}
		}
		color := colors[len(devs.keys)%len(colors)]
		for _, c := range colors {
			if !slices.Contains(used, c) {
				color = c
				break
			}
		}
		devs.set(id, object("name", text(name), "color", text(color)))
		return nil
	})
	if err != nil {
		return err
	}
	n, err := s.st.device(id)
	if err != nil {
		return err
	}
	if _, err := s.st.db.Exec(`UPDATE device SET secret=?,host=?,os=?,ip=?,version=? WHERE n=?`, secret, host, osName, ip, version, n); err != nil {
		return err
	}
	_, err = s.st.db.Exec(`UPDATE enroll SET state='ok' WHERE code=?`, code)
	return err
}

func (s *Server) irisDevice(r *http.Request) (n int64, id string, ok bool) {
	secret, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found || len(secret) < 32 {
		return 0, "", false
	}
	err := s.st.db.QueryRow(`SELECT n,id FROM device WHERE secret=?`, hashOf(secret)).Scan(&n, &id)
	return n, id, err == nil && s.cfg.current().device(id) != nil
}

// irisSpeed hears how a running speed test is going.
func (s *Server) irisSpeed(w http.ResponseWriter, r *http.Request) {
	dev, _, ok := s.irisDevice(r)
	if !ok {
		http.Error(w, "Argus не познаје овај уређај", 403)
		return
	}
	var l wire.Live
	if err := body(w, r, 16<<10, &l); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	s.speedLive(dev, l.ID, l)
	reply(w, struct{}{})
}

func (s *Server) irisReport(w http.ResponseWriter, r *http.Request) {
	dev, id, ok := s.irisDevice(r)
	if !ok {
		http.Error(w, "Argus не познаје овај уређај", 403)
		return
	}
	var p wire.Report
	if err := body(w, r, 8<<20, &p); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	now := time.Now().Unix()
	shift := int64(0)
	if off := now - p.Now; off > 5 || off < -5 { // the other clock is wrong
		shift = (off + 5) / wire.Slot * wire.Slot
	}
	if err := s.st.see(dev, short(p.Host, 60), short(p.OS, 40), short(p.Version, 20), clientIP(r).String(), p.Net, p.Gamemode); err != nil {
		http.Error(w, "база не ради", 500)
		return
	}
	for _, b := range p.Batches {
		if b.T += shift; b.T > now+wire.Slot || now-b.T > int64(keepFine/time.Second) {
			continue
		}
		s.take(dev, id, b)
	}
	for _, t := range p.Traces {
		t.T += shift
		s.trace(dev, t)
	}
	for _, x := range p.Speed {
		x.T += shift
		x.Error = short(x.Error, 200)
		s.speedDone(dev, x)
	}

	c := s.cfg.current()
	o := wire.Orders{Name: s.nameOf(id), Targets: c.wireTargets(), ISP: s.ispFor(p.Net.Router), Programs: c.Programs, Version: s.opt.Version}
	s.powerReport(dev, p.Now, p.Power, p.Net, &o)
	s.mu.Lock()
	for _, j := range s.jobs {
		if j.dev == dev && !j.started.IsZero() && !j.sent {
			o.Speed, j.sent = j.ticket, true
		}
	}
	if update.Newer(s.opt.Version, p.Version) {
		o.Update = (c.AutoIris || s.want[dev]) && !p.Gamemode
	} else {
		delete(s.want, dev)
	}
	s.mu.Unlock()
	reply(w, o)
}

// irisFiles are the installers this Argus carries. Iris updates itself from the same files.
var irisFiles = map[string]string{"iris-setup.exe": "application/vnd.microsoft.portable-executable", "iris-linux.tar.gz": "application/gzip"}

func (s *Server) irisFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	kind, ok := irisFiles[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.opt.Iris, name))
	if err != nil {
		http.Error(w, "Овај Argus нема уз себе "+name+".", 404)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.Error(w, "Датотека не може да се прочита.", 500)
		return
	}
	if sums, err := os.ReadFile(filepath.Join(s.opt.Iris, "SHA256SUMS")); err == nil {
		for _, line := range strings.Split(string(sums), "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[1] == name {
				w.Header().Set("X-Sha256", f[0])
			}
		}
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, st.ModTime(), f)
}
