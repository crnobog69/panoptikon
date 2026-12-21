package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"panoptikon/shared/wire"
)

func (s *Server) apiConfig(*http.Request) (any, error) {
	s.cfg.mu.Lock()
	defer s.cfg.mu.Unlock()
	s.cfg.load()
	out := M{"text": s.cfg.text, "path": filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(s.cfg.path)), "config.json"))}
	if s.cfg.bad != nil {
		out["error"] = s.cfg.bad.Error()
	}
	c, now := s.cfg.cfg, time.Now()
	next := func(p Plan) int64 {
		if !p.Enabled || p.Every <= 0 {
			return 0
		}
		_, t := p.due(now)
		return t.Unix()
	}
	plan := func(p Plan) M {
		return M{"enabled": p.Enabled, "every": p.Every, "start": time.Date(2000, 1, 1, p.Start/60, p.Start%60, 0, 0, time.UTC).Format("15:04"), "skip": p.Skip, "next": next(p)}
	}
	per := M{}
	for _, d := range c.Devices {
		p, ok := c.Plans[d.ID]
		if !ok {
			p = c.Together
		}
		per[d.ID] = plan(p)
	}
	kinds := M{}
	for k, m := range c.Alerts.Messages {
		kinds[k] = M{"enabled": m.Enabled, "priority": m.Priority, "above": m.Above}
	}
	out["speedtest"] = M{"perDevice": c.PerDevice, "together": plan(c.Together), "devices": per}
	out["alerts"] = M{"url": c.Alerts.URL, "cooldown": c.Alerts.Cooldown.Minutes(), "messages": kinds}
	out["programs"], out["autoArgus"], out["autoIris"] = c.Programs, c.AutoArgus, c.AutoIris
	return out, nil
}

func (s *Server) apiConfigSave(r *http.Request) (any, error) {
	var p struct {
		Text string
		Old  *string
	}
	if err := input(r, &p); err != nil {
		return nil, err
	}
	if err := s.cfg.save(p.Text, p.Old); err != nil {
		return nil, err
	}
	s.apply()
	return s.apiConfig(r)
}

// apiConfigEdit changes single values: [{"path": ["devices","kosmar","name"], "value": "Кошмар"}].
// Everything else in the file stays as it is. A null value removes the field.
func (s *Server) apiConfigEdit(r *http.Request) (any, error) {
	var ops []struct {
		Path  []string
		Value json.RawMessage
	}
	if err := input(r, &ops); err != nil {
		return nil, err
	}
	wrong := errors.New("захтев није исправан")
	err := s.cfg.edit(func(root *node) error {
		for _, op := range ops {
			v, err := parseJSON(string(op.Value))
			if err != nil || len(op.Path) == 0 {
				return wrong
			}
			at := root
			for _, k := range op.Path[:len(op.Path)-1] {
				next := at.get(k)
				if next == nil {
					next = object()
					at.set(k, next)
				}
				if next.kind != '{' {
					return wrong
				}
				at = next
			}
			if last := op.Path[len(op.Path)-1]; v.kind == 'n' {
				at.drop(last)
			} else {
				at.set(last, v)
			}
		}
		return nil
	})
	if err != nil {
		var l *lineError
		if errors.As(err, &l) && err == error(l) {
			return nil, errors.New(l.Msg) // the line belongs to a text the user has not seen
		}
		return nil, err
	}
	s.apply()
	return s.apiConfig(r)
}

// apiLocation names a router: as a new location, or as one more router of an old one.
func (s *Server) apiLocation(r *http.Request) (any, error) {
	var p struct{ MAC, Name string }
	if err := input(r, &p); err != nil {
		return nil, err
	}
	p.Name = strings.TrimSpace(short(p.Name, 40))
	if p.Name == "" {
		return nil, errors.New("упиши назив")
	}
	err := s.cfg.edit(func(root *node) error {
		locs := root.get("locations")
		if locs == nil {
			locs = object()
			root.set("locations", locs)
		}
		for _, l := range locs.kids {
			if n := l.get("name"); n != nil && strings.EqualFold(n.str, p.Name) {
				rs := l.get("routers")
				if rs == nil {
					rs = &node{kind: '['}
					l.set("routers", rs)
				}
				rs.kids = append(rs.kids, text(p.MAC))
				return nil
			}
		}
		id := slug(p.Name, "lokacija")
		for base, i := id, 2; locs.get(id) != nil; i++ {
			id = base + "-" + strconv.Itoa(i)
		}
		locs.set(id, object("name", text(p.Name), "routers", &node{kind: '[', kids: []*node{text(p.MAC)}}, "isp", object("name", text("auto"), "ping", text("auto"))))
		return nil
	})
	return M{"ok": true}, err
}

func (s *Server) apiEnroll(r *http.Request) (any, error) {
	var p struct{ Name string }
	if err := input(r, &p); err != nil {
		return nil, err
	}
	p.Name = strings.TrimSpace(short(p.Name, 40))
	if p.Name == "" {
		return nil, errors.New("упиши назив")
	}
	addr := tailscale()
	if addr == "" {
		return nil, errors.New("Tailscale није укључен на рачунару где ради Argus")
	}
	code, err := s.newCode(p.Name)
	if err != nil {
		return nil, err
	}
	if s.opt.Port != wire.Port {
		addr += ":" + strconv.Itoa(s.opt.Port)
	}
	return M{"code": code, "command": "iris connect " + code + "-" + addr}, nil
}

func (s *Server) apiEnrollState(r *http.Request) (any, error) {
	var state, host, ip, name string
	var created int64
	if s.st.db.QueryRow(`SELECT state,host,ip,name,created FROM enroll WHERE code=?`, r.FormValue("code")).Scan(&state, &host, &ip, &name, &created) != nil ||
		state == "new" && time.Since(time.Unix(created, 0)) > codeLife {
		return M{"state": "expired"}, nil
	}
	return M{"state": state, "host": host, "ip": ip, "name": name}, nil
}

func (s *Server) apiConfirm(r *http.Request) (any, error) {
	var p struct {
		Code string
		OK   bool
	}
	if err := input(r, &p); err != nil {
		return nil, err
	}
	return M{"ok": true}, s.confirm(p.Code, p.OK)
}

// apiRemove forgets a device. What it measured stays in the database.
func (s *Server) apiRemove(r *http.Request) (any, error) {
	var p struct{ ID string }
	if err := input(r, &p); err != nil {
		return nil, err
	}
	if p.ID == s.selfID {
		return nil, errors.New("ово је рачунар на ком ради Argus")
	}
	if err := s.cfg.edit(func(root *node) error {
		if d := root.get("devices"); d != nil {
			d.drop(p.ID)
		}
		if d := root.get("speedtest").get("per_device"); d != nil {
			d.drop(p.ID)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	_, err := s.st.db.Exec(`UPDATE device SET secret='' WHERE id=?`, p.ID)
	return M{"ok": true}, err
}

func (s *Server) apiToken(r *http.Request) (any, error) {
	var p struct{ Token string }
	if err := input(r, &p); err != nil {
		return nil, err
	}
	if strings.ContainsAny(p.Token, " \r\n\t") || len(p.Token) > 200 {
		return nil, errors.New("токен није исправан")
	}
	return M{"ok": true}, s.alerts.setToken(p.Token)
}

func (s *Server) apiTest(*http.Request) (any, error) {
	if !s.alerts.ready() {
		return nil, errors.New("упиши адресу и токен")
	}
	return M{"ok": true}, s.alerts.post("Argus", "Пробна порука.", 5)
}

func (s *Server) apiUpdate(r *http.Request) (any, error) {
	var p struct{ What, Dev string }
	if err := input(r, &p); err != nil {
		return nil, err
	}
	switch p.What {
	case "check":
		return M{"ok": true}, s.upd.check(r.Context())
	case "argus":
		return M{"ok": true}, s.upd.apply(context.WithoutCancel(r.Context()))
	case "iris":
		d, err := s.known(p.Dev)
		if err != nil {
			return nil, err
		}
		if !d.online() {
			return nil, errors.New(s.nameOf(p.Dev) + " се не јавља")
		}
		s.mu.Lock()
		s.want[d.n] = true
		s.mu.Unlock()
		return M{"ok": true}, nil
	}
	return nil, errors.New("захтев није исправан")
}
