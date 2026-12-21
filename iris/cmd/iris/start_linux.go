package main

import (
	"fmt"
	"os/exec"
)

func start() {
	if exec.Command("systemctl", "--user", "restart", "iris").Run() != nil {
		fmt.Println("Покрени мерење са: iris run")
	}
}
