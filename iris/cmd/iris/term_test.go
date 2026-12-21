package main

import (
	"bytes"
	"strings"
	"testing"
)

// The installers and other programs read what Iris says, so outside a terminal it is plain text.
func TestPlainOutsideATerminal(t *testing.T) {
	show := func(live bool) string {
		var b bytes.Buffer
		s := screen{&b, live}
		s.logo("v1.0.0")
		s.row("Argus", s.state(green, s.bold("повезан")))
		w := s.wait("чекам")
		w.say("још чекам")
		w.stop()
		return b.String()
	}
	if got, want := show(false), "Argus             повезан\nчекам\nјош чекам\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	got := show(true)
	if !strings.Contains(got, "v1.0.0") || !strings.Contains(got, "\x1b[38;5;114m●") || !strings.HasSuffix(got, "\x1b[?25h") {
		t.Errorf("%q", got)
	}
}
