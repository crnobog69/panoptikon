package main

import "os/exec"

func start() {
	if exec.Command("systemctl", "--user", "restart", "iris").Run() != nil {
		out.line(out.state(amber, "Покрени мерење са: iris run"))
	}
}
