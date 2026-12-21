package main

import (
	"os"
	"os/exec"
	"path/filepath"

	"panoptikon/iris/client"
)

// start opens the tray program next to this one; that is the part that measures.
func start() {
	if client.Running() {
		return
	}
	exe, _ := os.Executable()
	if err := exec.Command(filepath.Join(filepath.Dir(exe), "iris-tray.exe")).Start(); err != nil {
		out.line(out.state(red, "Iris не ради. Покрени iris-tray.exe."))
	}
}
