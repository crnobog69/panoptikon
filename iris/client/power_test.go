package client

import (
	"errors"
	"testing"
	"time"
)

func TestPower(t *testing.T) {
	t.Setenv("IRIS_HOME", t.TempDir())
	offs := 0
	var fail error
	shutdown, warn = func() error { offs++; return fail }, func(time.Duration) bool { return false }
	defer func() { shutdown, warn = systemOff, systemWarn }()
	allow := func(yes bool) { SaveControl(Control{Gamemode: "auto", PowerOff: yes}) }
	i := &Iris{}
	waiting := func() bool { return i.off.report().Until != 0 }
	now := time.Now()

	i.power(true, false)
	if waiting() {
		t.Fatal("counts down without permission")
	}
	allow(true)
	i.power(true, false)
	if i.tick(now); !waiting() || offs != 0 {
		t.Fatal("should wait a minute")
	}
	if i.power(false, true); waiting() {
		t.Error("not stopped from the page")
	}
	i.power(true, false)
	save("status.json", Status{OffAt: i.off.until()})
	if err := KeepOn(); err != nil {
		t.Error(err)
	}
	if !i.tick(now) || waiting() {
		t.Error("not stopped on the machine")
	}
	i.power(true, false)
	allow(false)
	if i.tick(now); waiting() {
		t.Error("taking the permission back should stop it")
	}
	if i.tick(now.Add(time.Hour)); offs != 0 {
		t.Fatal("went off after it was stopped")
	}
	allow(true)
	i.power(true, false)
	then := now.Add(offAfter + time.Second)
	i.tick(then)
	i.tick(then.Add(time.Second))
	if offs != 1 {
		t.Fatalf("%d shutdowns", offs)
	}
	if !i.tick(then.Add(offPatience+time.Second)) || i.off.report().Error == "" {
		t.Error("a program that held it was not reported")
	}
	fail = errors.New("no")
	i.power(true, false)
	if i.tick(then); waiting() || i.off.report().Error != "no" {
		t.Error("a refusal was not reported")
	}
}
