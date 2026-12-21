package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// colours tells whether f is a terminal.
func colours(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}
