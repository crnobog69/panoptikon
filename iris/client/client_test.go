package client

import (
	"testing"
	"time"
)

func TestFresh(t *testing.T) {
	for _, c := range []struct {
		age   int64
		game  bool
		fresh bool
	}{{5, false, true}, {40, false, false}, {58, true, true}, {90, true, false}} {
		if s := (Status{Time: time.Now().Unix() - c.age, Gamemode: c.game}); s.Fresh() != c.fresh {
			t.Errorf("%d s old, Gamemode %v: fresh is %v", c.age, c.game, s.Fresh())
		}
	}
}
