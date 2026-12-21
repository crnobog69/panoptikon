package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Colours of the 256 every terminal has, close to those on the web page.
const (
	red   = 203
	amber = 215
	green = 114
	gray  = 245
)

// Iris is the goddess of the rainbow.
var rainbow = []int{203, 209, 215, 221, 185, 149, 114, 79, 80, 75, 111, 141, 177}

// screen is where the words go. In a real terminal it has colours, the logo and lines that
// move; a file or another program gets the plain text.
type screen struct {
	w    io.Writer
	live bool
}

var out, bad = open(os.Stdout), open(os.Stderr)

func open(f *os.File) screen {
	switch {
	case os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb":
		return screen{f, false}
	case os.Getenv("FORCE_COLOR") != "":
		return screen{f, true}
	}
	return screen{f, colours(f)}
}

func (s screen) paint(c int, t string) string {
	if !s.live || t == "" {
		return t
	}
	return fmt.Sprintf("\x1b[38;5;%dm%s\x1b[39m", c, t)
}

func (s screen) bold(t string) string {
	if !s.live {
		return t
	}
	return "\x1b[1m" + t + "\x1b[22m"
}

func (s screen) line(t string) {
	if s.live && t != "" {
		t = "  " + t
	}
	fmt.Fprintln(s.w, t)
}

// row is a label with its value.
func (s screen) row(label, value string) {
	s.line(s.paint(gray, fmt.Sprintf("%-18s", label)) + value)
}

// state is a value with a coloured dot in front.
func (s screen) state(c int, t string) string {
	if !s.live {
		return t
	}
	return s.paint(c, "●") + " " + t
}

// The monogram and the name, one character for one pixel. Two rows share a line of text.
var (
	monogram = []string{
		"######..",
		"#######.",
		"###..###",
		"##....##",
		"##....##",
		"###..###",
		"#######.",
		"######..",
		"###.....",
		"##......",
	}
	name = []string{
		"",
		"",
		"###.####..###..####",
		".#..#...#..#..#....",
		".#..####...#...###.",
		".#..#..#...#......#",
		"###.#...#.###.####.",
		"",
		"",
		"",
	}
)

func pixels(rows []string, line, width int, colour func(x int) string) string {
	at := func(x, y int) bool { return x < len(rows[y]) && rows[y][x] == '#' }
	var b strings.Builder
	for x := range width {
		up, down := at(x, line*2), at(x, line*2+1)
		switch {
		case up && down:
			b.WriteString(colour(x) + "█")
		case up:
			b.WriteString(colour(x) + "▀")
		case down:
			b.WriteString(colour(x) + "▄")
		default:
			b.WriteByte(' ')
		}
	}
	return b.String() + "\x1b[39m"
}

// logo prints the head of a page, with one line of small text under the name.
func (s screen) logo(under string) {
	if !s.live {
		return
	}
	s.line("")
	for i := range len(monogram) / 2 {
		t := pixels(monogram, i, 8, func(int) string { return "\x1b[38;5;231m" }) + s.paint(gray, "  │  ")
		if i == 4 {
			t += s.paint(gray, under)
		} else {
			t += pixels(name, i, 19, func(x int) string { return fmt.Sprintf("\x1b[38;5;%dm", rainbow[x*len(rainbow)/19]) })
		}
		s.line(t)
	}
	s.line("")
}

// waiting shows that something is going on until it is stopped. The eye walks from side to side.
type waiting struct {
	s    screen
	mu   sync.Mutex
	text string
	quit chan struct{}
	gone sync.WaitGroup
}

func (s screen) wait(text string) *waiting {
	w := &waiting{s: s, quit: make(chan struct{})}
	w.say(text)
	if !s.live {
		return w
	}
	fmt.Fprint(s.w, "\x1b[?25l")
	w.gone.Go(func() {
		const cells = 5
		t := time.NewTicker(120 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			at := i % (2*cells - 2)
			at = min(at, 2*cells-2-at)
			w.mu.Lock()
			text := w.text
			w.mu.Unlock()
			fmt.Fprint(s.w, "\r\x1b[K  "+s.paint(gray, strings.Repeat("·", at))+s.paint(rainbow[i/2%len(rainbow)], "●")+s.paint(gray, strings.Repeat("·", cells-1-at))+"  "+text)
			select {
			case <-w.quit:
				return
			case <-t.C:
			}
		}
	})
	return w
}

func (w *waiting) say(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.text = text; !w.s.live {
		w.s.line(text)
	}
}

func (w *waiting) stop() {
	if !w.s.live {
		return
	}
	close(w.quit)
	w.gone.Wait()
	fmt.Fprint(w.s.w, "\r\x1b[K\x1b[?25h")
}
