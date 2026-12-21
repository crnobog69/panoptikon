package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultConfigKeepsItsShape(t *testing.T) {
	text := defaultConfig("kosmar")
	root, err := parseJSON(text)
	if err != nil {
		t.Fatal(err)
	}
	if got := root.print(0) + "\n"; got != text {
		t.Fatalf("printed differently:\n%s", got)
	}
	c, err := readConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.home().Name != "Valve, Беч" || !c.AutoArgus || c.Alerts.Messages[msgDown].Priority != 10 || c.Together.Every != 3 {
		t.Fatalf("%+v", c)
	}
}

func TestConfigErrorsNameTheLine(t *testing.T) {
	base := defaultConfig("kosmar")
	for _, x := range []struct{ from, to, want string }{
		{`"every_hours": 3`, `"every_hours": "3"`, "Ред 12: every_hours мора бити број"},
		{`"every_hours": 3`, `"every_hours": 0`, "Ред 12: every_hours мора бити од 1 до 168"},
		{`"start_at": "00:00"`, `"start_at": "25:00"`, "Ред 12: start_at мора бити време, на пример 07:30"},
		{`"priority": 10`, `"priority": 11`, "Ред 23: priority мора бити од 0 до 10"},
		{`"iris_auto": true`, `"iris_atuo": true`, "Ред 32: непознато поље iris_atuo"},
		{`"color": "blue"`, `"color": "plava"`, "Ред 3: color мора бити blue, amber, violet, pink, teal"},
		{`"ping": "1.1.1.1"`, `"ping": "one.one"`, "Ред 7: ping мора бити IPv4 адреса"},
		{`"locations": {},`, `"locations": {}`, "Ред 6: недостаје зарез или }"},
		{`"iris_auto": true`, `"iris_auto": true,`, "Ред 33: вишак зареза испред }"},
		{`"gotify.token"`, `"../gotify.token"`, "Ред 20: gotify_token_file мора бити само назив датотеке"},
		{`"per_device": {}`, `"per_device": {"nekron": {}}`, "Ред 13: уређај nekron није у devices"},
	} {
		if !strings.Contains(base, x.from) {
			t.Fatalf("missing %s", x.from)
		}
		_, err := check(strings.Replace(base, x.from, x.to, 1))
		if err == nil || err.Error() != x.want {
			t.Errorf("%s: got %v, want %s", x.to, err, x.want)
		}
	}
	if _, err := check(`{}`); err != nil {
		t.Errorf("an empty config must work: %v", err)
	}
	for _, s := range []string{"", "{", "[]", `{"a":`, `{"devices": []}`, "{\"devices\": {\"a\": {\"name\": \"x\n\"}}}", strings.Repeat("[", 500)} {
		if _, err := check(s); err == nil {
			t.Errorf("%.20q passed", s)
		}
	}
}

func TestConfigFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	f, err := openConfig(p, "kosmar")
	if err != nil {
		t.Fatal(err)
	}
	err = f.edit(func(root *node) error {
		root.get("locations").set("bg", object("name", text("Бг"), "routers", &node{kind: '[', kids: []*node{text("02-00-5E-10-00-01")}}))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if l := f.current().at("02:00:5e:10:00:01"); l == nil || l.Name != "Бг" {
		t.Fatalf("location not found: %+v", f.current().Locations)
	}
	// somebody breaks the file: the last good version stays in use
	os.WriteFile(p, []byte(strings.Replace(f.text, `"every_hours": 3`, `"every_hours": tri`, 1)), 0o644)
	os.Chtimes(p, time.Now(), time.Now().Add(time.Second))
	if !f.reload() || f.bad == nil || f.current().at("02:00:5e:10:00:01") == nil {
		t.Fatalf("bad=%v", f.bad)
	}
	if err := f.edit(func(*node) error { return nil }); err == nil {
		t.Fatal("a broken file must not be edited")
	}
	old := "something else"
	if err := f.save(defaultConfig("kosmar"), &old); err != errConflict {
		t.Fatalf("got %v", err)
	}
	if err := f.save(defaultConfig("kosmar"), &f.text); err != nil || f.bad != nil {
		t.Fatal(err, f.bad)
	}
}
