package agent

import (
	"testing"

	"panoptikon/shared/wire"
)

func TestJitter(t *testing.T) {
	a, row := New("test"), &wire.Row{}
	for _, x := range []answer{
		{100, 10, "home"},   // the first has nothing before it
		{101, 12, "home"},   // 2
		{103, 11, "home"},   // 1, the one in between was lost
		{103, 90, "home"},   // came twice in the same second
		{200, 50, "home"},   // after a break
		{201, 20, "office"}, // behind another router
		{202, 20.5, "office"},
	} {
		a.jitter(row, "1.1.1.1", x)
	}
	if row.Pairs != 3 || row.Jitter != 3.5 {
		t.Errorf("%d pairs, %v ms", row.Pairs, row.Jitter)
	}
}
