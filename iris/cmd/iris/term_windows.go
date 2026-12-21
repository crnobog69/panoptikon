package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// colours tells whether f is a console, and lets it understand colours.
func colours(f *os.File) bool {
	h, mode := windows.Handle(f.Fd()), uint32(0)
	return windows.GetConsoleMode(h, &mode) == nil && windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
