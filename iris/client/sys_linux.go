package client

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"panoptikon/shared/update"
)

var ErrRunning = errors.New("Iris већ ради")

func lock() (free func(), err error) {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(Dir(), "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, ErrRunning
	}
	return func() { f.Close() }, nil
}

func lowPriority(on bool) {
	if on {
		syscall.Setpriority(syscall.PRIO_PROCESS, 0, 5) // cannot be raised again without root; harmless
	}
}

// install puts the new program in place of this one; systemd starts it when this one ends.
func install(ctx context.Context, l Link, version string) error {
	p, err := fetch(ctx, l, "iris-linux.tar.gz")
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if err := update.Unpack(p, dir); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, "iris-"+runtime.GOARCH))
	if err != nil {
		return err
	}
	if err := os.WriteFile(self+".new", b, 0o755); err != nil {
		return err
	}
	return os.Rename(self+".new", self)
}

// systemOff asks logind, which lets an ordinary user turn off his own machine and refuses while
// a program holds it.
func systemOff() error {
	if err := exec.Command("busctl", "--system", "call", "org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", "PowerOff", "b", "false").Run(); err != nil {
		return errors.New("Linux није прихватио наредбу")
	}
	return nil
}

func systemWarn(d time.Duration) (cancel bool) {
	exec.Command("notify-send", "-u", "critical", "Iris", "Argus гаси овај рачунар за један минут. Откажи: iris power cancel").Run()
	return false
}
