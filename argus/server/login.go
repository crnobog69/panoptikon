package server

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The login guards the web page. It is optional: until somebody makes one, the page is open
// to the home network, as before, but then no computer can be turned on or off from it. Iris
// does not use it, a device proves itself with the secret it got when it was added.
//
// login.json holds only a hash. A forgotten password is solved by deleting the file.

const (
	loginRounds = 600_000
	sessionLife = 90 * 24 * time.Hour
	cookieName  = "argus"
	maxMisses   = 5
	missPause   = time.Minute
)

type loginData struct {
	User   string `json:"user"`
	Salt   string `json:"salt"`
	Hash   string `json:"hash"`
	Rounds int    `json:"rounds"`
}

type miss struct {
	n     int
	until time.Time
}

type loginGuard struct {
	mu     sync.Mutex // misses
	hash   sync.Mutex // one password at a time, so guessing cannot keep the machine busy
	misses map[netip.Addr]miss
}

var errLogin = errors.New("пријави се")

func (s *Server) loginPath() string { return filepath.Join(s.opt.Data, "login.json") }

// readLogin: a file that is there but cannot be read must not open the page.
func (s *Server) readLogin() (l loginData, exists bool) {
	b, err := os.ReadFile(s.loginPath())
	if err != nil {
		return l, !os.IsNotExist(err)
	}
	if json.Unmarshal(b, &l) != nil {
		l = loginData{}
	}
	return l, true
}

func derive(password, salt string, rounds int) string {
	k, err := pbkdf2.Key(sha256.New, password, []byte(salt), rounds, 32)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(k)
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) writeLogin(user, password string) error {
	user = strings.TrimSpace(user)
	if user == "" || utf8.RuneCountInString(user) > 40 || short(user, 40) != user {
		return errors.New("корисничко име није исправно")
	}
	if n := utf8.RuneCountInString(password); n < 8 || n > 200 {
		return errors.New("лозинка треба да има бар 8 знакова")
	}
	l := loginData{User: user, Salt: random(), Rounds: loginRounds}
	l.Hash = derive(password, l.Salt, l.Rounds)
	b, _ := json.Marshal(l)
	tmp := s.loginPath() + ".new"
	if l.Hash == "" || os.WriteFile(tmp, b, 0o600) != nil || os.Rename(tmp, s.loginPath()) != nil {
		return errors.New("налог није сачуван")
	}
	return nil
}

// verify checks a password and slows down whoever keeps missing.
func (s *Server) verify(ip netip.Addr, user, password string) error {
	s.login.hash.Lock()
	defer s.login.hash.Unlock()
	s.login.mu.Lock()
	m := s.login.misses[ip]
	s.login.mu.Unlock()
	if time.Now().Before(m.until) {
		return errors.New("превише покушаја, сачекај један минут")
	}
	l, _ := s.readLogin()
	ok := false
	if len(password) <= 1000 && l.Rounds > 0 && l.Hash != "" {
		same := subtle.ConstantTimeCompare([]byte(derive(password, l.Salt, l.Rounds)), []byte(l.Hash)) == 1
		ok = same && strings.EqualFold(strings.TrimSpace(user), l.User)
	}
	s.login.mu.Lock()
	defer s.login.mu.Unlock()
	if ok {
		delete(s.login.misses, ip)
		return nil
	}
	if s.login.misses == nil || len(s.login.misses) > 1000 {
		s.login.misses = map[netip.Addr]miss{}
	}
	if m.n++; m.n >= maxMisses {
		m = miss{until: time.Now().Add(missPause)}
	}
	s.login.misses[ip] = m
	return errors.New("корисничко име или лозинка нису тачни")
}

func (s *Server) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil || len(c.Value) != 64 {
		return false
	}
	var last int64
	h, now := hashOf(c.Value), time.Now()
	if s.st.db.QueryRow(`SELECT last FROM session WHERE token=?`, h).Scan(&last) != nil || now.Sub(time.Unix(last, 0)) > sessionLife {
		return false
	}
	if now.Unix()-last > 3600 {
		s.st.db.Exec(`UPDATE session SET last=? WHERE token=?`, now.Unix(), h)
	}
	return true
}

func cookie(value string, age int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteStrictMode}
}

func (s *Server) startSession(w http.ResponseWriter) error {
	token, now := random(), time.Now()
	s.st.db.Exec(`DELETE FROM session WHERE last<?`, now.Add(-sessionLife).Unix())
	if _, err := s.st.db.Exec(`INSERT INTO session(token,last) VALUES(?,?)`, hashOf(token), now.Unix()); err != nil {
		return errors.New("пријава није сачувана")
	}
	http.SetCookie(w, cookie(token, 400*24*3600))
	return nil
}

// open lists what works without signing in: the page itself, which holds no data, and what
// Iris uses with its own secret or code.
func open(path string) bool {
	return !strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/api/iris/") || path == "/api/health" || path == "/api/login"
}

func (s *Server) needLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !open(r.URL.Path) {
			if _, exists := s.readLogin(); exists && !s.signedIn(r) {
				complain(w, 401, errLogin)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) loginRoutes(m *http.ServeMux) {
	type form struct{ User, Password, Old string }
	handle := func(path string, f func(w http.ResponseWriter, r *http.Request, p form) error) {
		m.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			var p form
			err := body(w, r, 4<<10, &p)
			if err == nil {
				err = f(w, r, p)
			}
			if err != nil {
				complain(w, 400, err)
				return
			}
			reply(w, M{"ok": true})
		})
	}
	handle("POST /api/login", func(w http.ResponseWriter, r *http.Request, p form) error {
		if err := s.verify(clientIP(r), p.User, p.Password); err != nil {
			return err
		}
		return s.startSession(w)
	})
	// makes the account, or changes it when the old password is right
	handle("POST /api/account", func(w http.ResponseWriter, r *http.Request, p form) error {
		if l, exists := s.readLogin(); exists {
			if err := s.verify(clientIP(r), l.User, p.Old); err != nil {
				return errors.New("садашња лозинка није тачна, или је било превише покушаја")
			}
		}
		if err := s.writeLogin(p.User, p.Password); err != nil {
			return err
		}
		s.st.db.Exec(`DELETE FROM session`) // everybody else signs in again
		return s.startSession(w)
	})
	handle("POST /api/logout", func(w http.ResponseWriter, r *http.Request, _ form) error {
		if c, err := r.Cookie(cookieName); err == nil {
			s.st.db.Exec(`DELETE FROM session WHERE token=?`, hashOf(c.Value))
		}
		http.SetCookie(w, cookie("", -1))
		return nil
	})
}
