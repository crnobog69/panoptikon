package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// alerter sends messages to Gotify, not more often than the config allows for each kind.
type alerter struct {
	dir  string
	cfg  func() *Config
	mu   sync.Mutex
	sent map[string]time.Time
	fail string // why the last message did not arrive
}

func (a *alerter) token() string {
	b, _ := os.ReadFile(filepath.Join(a.dir, a.cfg().Alerts.TokenFile))
	return strings.TrimSpace(string(b))
}

func (a *alerter) setToken(t string) error {
	return os.WriteFile(filepath.Join(a.dir, a.cfg().Alerts.TokenFile), []byte(strings.TrimSpace(t)+"\n"), 0o600)
}

func (a *alerter) ready() bool { return a.cfg().Alerts.URL != "" && a.token() != "" }

func (a *alerter) problem() string { a.mu.Lock(); defer a.mu.Unlock(); return a.fail }

func (a *alerter) send(kind, title, body string) {
	c := a.cfg().Alerts
	m := c.Messages[kind]
	if !m.Enabled || !a.ready() {
		return
	}
	a.mu.Lock()
	wait := time.Since(a.sent[kind]) < c.Cooldown && kind != msgDevice
	if !wait {
		a.sent[kind] = time.Now()
	}
	a.mu.Unlock()
	if wait {
		return
	}
	go func() {
		for try := range 3 {
			err := a.post(title, body, m.Priority)
			if err == nil {
				return
			}
			log.Printf("gotify: %v", err)
			time.Sleep(time.Duration(20*(try+1)) * time.Second)
		}
	}()
}

func (a *alerter) post(title, body string, priority int) (err error) {
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.fail = ""; err != nil {
			a.fail = err.Error()
		}
	}()
	c := a.cfg().Alerts
	b, _ := json.Marshal(map[string]any{"title": title, "message": body, "priority": priority})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/message", bytes.NewReader(b))
	if err != nil {
		return errors.New("Gotify адреса није исправна")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gotify-Key", a.token())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.New("Gotify не одговара")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403:
		return fmt.Errorf("Gotify одбија токен (%d)", res.StatusCode)
	case res.StatusCode != 200:
		return fmt.Errorf("Gotify је вратио %d", res.StatusCode)
	}
	return nil
}
