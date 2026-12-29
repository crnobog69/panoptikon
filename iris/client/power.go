package client

import (
	"errors"
	"log"
	"time"

	"panoptikon/shared/wire"
)

const (
	offAfter    = time.Minute      // time to stop it, here or on the page
	offPatience = 90 * time.Second // still here after this: it did not go off
)

// countdown is written only by the goroutine that reports, under Iris.mu.
type countdown struct {
	at, gone time.Time // when it goes off; when the system was told to
	err      string
}

func (c *countdown) until() int64 {
	if c.at.IsZero() {
		return 0
	}
	return c.at.Unix()
}

func (c *countdown) report() *wire.Power {
	return &wire.Power{Allowed: LoadControl().PowerOff, Until: c.until(), Error: c.err}
}

// what the system does; the tests put something harmless here
var shutdown, warn = systemOff, systemWarn

func (i *Iris) setOff(at, gone time.Time, err string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.off.at, i.off.gone = at, gone
	if err != "" {
		i.off.err = err
		log.Print("power: " + err)
	}
}

// power obeys Argus only if this machine said that it may.
func (i *Iris) power(off, cancel bool) {
	switch {
	case cancel && !i.off.at.IsZero():
		i.setOff(time.Time{}, time.Time{}, "")
		log.Print("power: stopped by Argus")
	case off && !cancel && i.off.at.IsZero() && LoadControl().PowerOff:
		setKeepOn(false)
		at := time.Now().Add(offAfter)
		i.setOff(at, time.Time{}, "")
		log.Print("power: off in a minute, asked by Argus")
		ask := warn
		go func() {
			if ask(offAfter) {
				KeepOn()
			}
		}()
	}
}

// tick runs every second. It returns true when Argus should hear about a change at once.
func (i *Iris) tick(now time.Time) bool {
	switch {
	case !i.off.gone.IsZero():
		if now.Sub(i.off.gone) > offPatience {
			i.setOff(time.Time{}, time.Time{}, "рачунар се није угасио")
			return true
		}
	case i.off.at.IsZero():
	case LoadControl().KeepOn || !LoadControl().PowerOff:
		setKeepOn(false)
		i.setOff(time.Time{}, time.Time{}, "")
		log.Print("power: stopped here")
		return true
	case !now.Before(i.off.at):
		i.keep()
		if err := shutdown(); err != nil {
			i.setOff(time.Time{}, time.Time{}, err.Error())
			return true
		}
		i.setOff(time.Time{}, now, "")
	}
	return false
}

func setKeepOn(on bool) {
	if c := LoadControl(); c.KeepOn != on {
		c.KeepOn = on
		if err := SaveControl(c); err != nil {
			log.Printf("control.json: %v", err)
		}
	}
}

// KeepOn stops the countdown from the tray, the terminal or the warning.
func KeepOn() error {
	if s, ok := LoadStatus(); !ok || s.OffAt <= time.Now().Unix() {
		return errors.New("нема гашења које чека")
	}
	c := LoadControl()
	c.KeepOn = true
	return SaveControl(c)
}
