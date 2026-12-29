package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panoptikon/shared/agent"
	"panoptikon/shared/wire"
)

func TestLoginAndPower(t *testing.T) {
	dir := t.TempDir()
	st := testStore(t)
	cfg, err := openConfig(filepath.Join(dir, "config.json"), "kosmar")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.save(`{"devices":{"kosmar":{},"nekron":{}}}`, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, cfg: cfg, opt: Options{Data: dir}, selfID: "kosmar", agent: agent.New("kosmar"), want: map[int64]bool{}, watch: map[int64]*watcher{}, told: map[int64]string{}, upd: &updater{dir: dir}}
	s.alerts = &alerter{dir: dir, cfg: cfg.current, sent: map[string]time.Time{}}
	s.self, _ = st.device("kosmar")
	n := wire.Net{Router: mac, Gateway: "192.168.1.1", Link: "wired", MAC: "02:00:00:00:00:01"}
	st.see(s.self, "kosmar", "linux", "v1", "", n, false)
	nekron, _ := st.device("nekron")
	secret := strings.Repeat("a", 64)
	st.db.Exec(`UPDATE device SET secret=? WHERE n=?`, hashOf(secret), nekron)

	web := httptest.NewServer(s.handler())
	defer web.Close()
	client := func() *http.Client { j, _ := cookiejar.New(nil); return &http.Client{Jar: j} }
	do := func(c *http.Client, method, path, body string) (int, string) {
		t.Helper()
		r, _ := http.NewRequest(method, web.URL+path, strings.NewReader(body))
		if strings.HasPrefix(path, "/api/iris/") {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	me, other := client(), client()
	want := func(name string, c *http.Client, method, path, body string, code int, has string) {
		t.Helper()
		if got, text := do(c, method, path, body); got != code || !strings.Contains(text, has) {
			t.Errorf("%s: %d %.300s", name, got, text)
		}
	}
	report := func(power string) string {
		_, x := do(other, "POST", "/api/iris/report", `{"net":{"router":"`+mac+`","link":"wired","mac":"02:00:00:00:00:02"},"power":`+power+`}`)
		return x
	}

	want("open without an account", other, "GET", "/api/state", "", 200, `"exists":false`)
	report(`{"allowed":true}`)
	want("no power without an account", other, "POST", "/api/power", `{"Dev":"nekron","What":"off"}`, 400, "налог")
	want("short password", me, "POST", "/api/account", `{"User":"ro","Password":"1234567"}`, 400, "8")
	want("make", me, "POST", "/api/account", `{"User":"ro","Password":"dovoljno duga"}`, 200, "ok")
	want("in", me, "GET", "/api/state", "", 200, `"power":"off"`)
	for _, p := range []string{"/api/state", "/api/config", "/api/signature", "/api/nema"} {
		want("out "+p, other, "GET", p, "", 401, "пријави")
	}
	for _, p := range []string{"/api/export/pdf", "/api/power", "/api/account", "/api/data/wipe", "/api/logout"} {
		want("out "+p, other, "POST", p, `{}`, 401, "пријави")
	}
	want("page", other, "GET", "/", "", 200, "Argus")
	want("health", other, "GET", "/api/health", "", 200, "ok")
	if b, _ := os.ReadFile(s.loginPath()); strings.Contains(string(b), "dovoljno") {
		t.Error("the password is in the file")
	}

	// off: once, and only when the machine allows it
	press := func(what string, code int) {
		t.Helper()
		want(what, me, "POST", "/api/power", `{"Dev":"nekron","What":"`+what+`"}`, code, "")
	}
	if x := report(`{"allowed":false}`); strings.Contains(x, "turn_off") {
		t.Error("turned off unasked")
	}
	press("off", 400)
	report(`{"allowed":true}`)
	press("off", 200)
	want("waiting", me, "GET", "/api/state", "", 200, `"power":"waiting"`)
	if x := report(`{"allowed":true}`); !strings.Contains(x, `"turn_off":true`) {
		t.Errorf("no order: %s", x)
	}
	if x := report(`{"allowed":true,"until":40}`); strings.Contains(x, "turn_off") {
		t.Error("ordered twice")
	}
	if left := time.Until(s.power.off[nekron].end); left < 35*time.Second || left > 40*time.Second {
		t.Errorf("the countdown does not follow the device: %v", left)
	}
	want("counting", me, "GET", "/api/state", "", 200, `"power":"stopping"`)
	press("cancel", 200)
	want("cancelling", me, "GET", "/api/state", "", 200, `"power":"cancelling"`)
	if x := report(`{"allowed":true,"until":40}`); !strings.Contains(x, `"keep_on":true`) {
		t.Errorf("not stopped: %s", x)
	}
	report(`{"allowed":true}`)
	want("stopped", me, "GET", "/api/state", "", 200, `"power":"off"`)
	// once the time has run out it cannot be stopped, and it stays that way until the computer is gone
	press("off", 200)
	report(`{"allowed":true}`)
	s.power.off[nekron].end = time.Now().Add(-time.Second)
	report(`{"allowed":true}`)
	want("going", me, "GET", "/api/state", "", 200, `"power":"going"`)
	press("cancel", 400)
	report(`{"allowed":true,"error":"није прошло"}`)
	want("it did not go off", me, "GET", "/api/state", "", 200, `"power":"off","powerError":"није прошло"`)
	// a computer that comes back later must not get an old order
	press("off", 200)
	s.power.off[nekron].asked = time.Now().Add(-orderLife - time.Second)
	if x := report(`{"allowed":true}`); strings.Contains(x, "turn_off") {
		t.Error("an old order was carried out")
	}
	// on is offered only to a computer on a cable behind the same router
	st.db.Exec(`UPDATE device SET last=last-600 WHERE n=?`, nekron)
	want("on", me, "GET", "/api/state", "", 200, `"power":"on"`)
	s.power.wake[nekron] = time.Now()
	want("waking", me, "GET", "/api/state", "", 200, `"power":"waking"`)
	s.power.wake[nekron] = time.Now().Add(-wakeLife)
	want("it did not wake", me, "GET", "/api/state", "", 200, `"power":"on","powerError":"`+notWoken)
	st.db.Exec(`UPDATE device SET link='wifi' WHERE n=?`, nekron)
	want("not over Wi-Fi", me, "GET", "/api/state", "", 200, `"power":""`)
	press("on", 400)

	want("wrong old password", me, "POST", "/api/account", `{"User":"ro","Password":"nova lozinka","Old":"x"}`, 400, "")
	s.login.misses = nil
	want("sign in", other, "POST", "/api/login", `{"User":"RO","Password":"dovoljno duga"}`, 200, "ok")
	want("change", me, "POST", "/api/account", `{"User":"ro","Password":"nova lozinka","Old":"dovoljno duga"}`, 200, "ok")
	want("still in", me, "GET", "/api/state", "", 200, "")
	want("the other one is out", other, "GET", "/api/state", "", 401, "")
	want("sign out", me, "POST", "/api/logout", `{}`, 200, "")
	want("signed out", me, "GET", "/api/state", "", 401, "")
	for range maxMisses {
		want("miss", me, "POST", "/api/login", `{"User":"ro","Password":"x"}`, 400, "нису тачни")
	}
	want("pause", me, "POST", "/api/login", `{"User":"ro","Password":"nova lozinka"}`, 400, "сачекај")
	os.WriteFile(s.loginPath(), []byte("{"), 0o600)
	want("a broken file stays locked", client(), "GET", "/api/state", "", 401, "")
}

func TestMagic(t *testing.T) {
	b, err := magic("10:ff:e0:00:00:01")
	if err != nil || len(b) != 102 || b[5] != 255 || b[6] != 0x10 || b[101] != 1 {
		t.Errorf("%x, %v", b, err)
	}
	p := []netip.Prefix{netip.MustParsePrefix("172.17.0.1/16"), netip.MustParsePrefix("192.168.1.8/24"), netip.MustParsePrefix("10.1.2.3/20")}
	for gw, want := range map[string]string{"192.168.1.1": "192.168.1.255", "10.1.0.1": "10.1.15.255", "8.8.8.8": "invalid IP"} {
		if a, _ := broadcast(p, netip.MustParseAddr(gw)); a.String() != want {
			t.Errorf("%s: %s", gw, a)
		}
	}
}
