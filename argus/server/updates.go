package server

import (
	"context"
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

	"panoptikon/shared/update"
)

// updater looks for new releases on GitHub. Argus updates itself from there; Iris gets its
// update from Argus, so both always speak the same version.
type updater struct {
	dir, own, repo string
	Restart        func() // starts the program again after an update

	mu      sync.Mutex
	latest  string
	checked time.Time
	fail    string
	working bool
	assets  map[string]string
}

func (u *updater) state() (latest string, checked time.Time, fail string, working bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.latest, u.checked, u.fail, u.working
}

func (u *updater) request(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if b, err := os.ReadFile(filepath.Join(u.dir, "github.token")); err == nil {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(b)))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("GitHub не одговара")
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		if res.StatusCode == 404 {
			return nil, errors.New("на GitHub-у још нема објављене верзије")
		}
		return nil, fmt.Errorf("GitHub је вратио %d", res.StatusCode)
	}
	return res, nil
}

func (u *updater) check(ctx context.Context) (err error) {
	defer func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.checked, u.fail = time.Now(), ""; err != nil {
			u.fail = err.Error()
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := u.request(ctx, "https://api.github.com/repos/"+u.repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var r struct {
		Tag    string `json:"tag_name"`
		Assets []struct{ Name, URL string }
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil {
		return errors.New("GitHub је послао нешто неочекивано")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.latest, u.assets = r.Tag, map[string]string{}
	for _, a := range r.Assets {
		u.assets[a.Name] = a.URL
	}
	return nil
}

func (u *updater) fetch(ctx context.Context, name string, to io.Writer) error {
	u.mu.Lock()
	url := u.assets[name]
	u.mu.Unlock()
	if url == "" {
		return fmt.Errorf("у новој верзији нема датотеке %s", name)
	}
	res, err := u.request(ctx, url, "application/octet-stream")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(to, io.LimitReader(res.Body, 300<<20))
	return err
}

// apply downloads the latest version, checks it and restarts into it.
func (u *updater) apply(ctx context.Context) (err error) {
	u.mu.Lock()
	latest := u.latest
	if u.working {
		u.mu.Unlock()
		return errors.New("ажурирање је већ у току")
	}
	u.working = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.working = false; err != nil {
			u.fail = err.Error()
		}
	}()
	if runtime.GOOS != "linux" {
		return errors.New("Argus се сам ажурира само у Docker-у")
	}
	if !update.Newer(latest, u.own) {
		return errors.New("већ је инсталирана најновија верзија")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	name := "argus-linux-" + runtime.GOARCH + ".tar.gz"
	var sums strings.Builder
	if err := u.fetch(ctx, "SHA256SUMS", &sums); err != nil {
		return err
	}
	f, err := os.CreateTemp(u.dir, "update-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = u.fetch(ctx, name, f)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := update.Verify(f.Name(), name, sums.String()); err != nil {
		return err
	}
	if err := update.Install(u.dir, latest, f.Name()); err != nil {
		return err
	}
	log.Printf("updated from %s to %s", u.own, latest)
	go func() { time.Sleep(time.Second); u.Restart() }()
	return nil
}

// loop checks every six hours and updates by itself when the config allows it and nothing
// is being measured that a restart would break.
func (u *updater) loop(ctx context.Context, auto, quiet func() bool) {
	if u.own == "dev" {
		return
	}
	time.AfterFunc(time.Minute, func() { update.Healthy(u.dir, u.own) })
	next := time.Now().Add(2 * time.Minute)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if now.After(next) {
				next = now.Add(6 * time.Hour)
				if err := u.check(ctx); err != nil {
					next = now.Add(time.Hour)
				}
			}
			latest, _, _, _ := u.state()
			if auto() && quiet() && update.Newer(latest, u.own) && update.Bad(u.dir) != latest {
				if err := u.apply(ctx); err != nil {
					log.Printf("update: %v", err)
					time.Sleep(10 * time.Minute)
				}
			}
		}
	}
}
