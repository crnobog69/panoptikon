package client

import (
	"slices"
	"testing"
)

// Without "/f" one program with unsaved work would keep the machine on.
func TestForce(t *testing.T) {
	if !slices.Equal(offArgs, []string{"/s", "/f", "/t", "0"}) {
		t.Errorf("%v", offArgs)
	}
}
