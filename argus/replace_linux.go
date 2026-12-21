package main

import (
	"os"
	"syscall"
)

func replace(bin string, env []string) error {
	return syscall.Exec(bin, append([]string{bin}, os.Args[1:]...), env)
}
