package client

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
)

// On Linux Iris is a service of the user; "linger" starts those without anybody signed in.

func BootSet() bool {
	u, err := user.Current()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join("/var/lib/systemd/linger", u.Username))
	return err == nil
}

func SetBoot(on bool) error {
	do := map[bool]string{true: "enable-linger", false: "disable-linger"}[on]
	if exec.Command("loginctl", do).Run() != nil {
		return errors.New("систем није дозволио: loginctl " + do)
	}
	return nil
}
