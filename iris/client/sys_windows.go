package client

import (
	"context"
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

const mutexName, quitName = `Local\IrisRunning`, `Local\IrisQuit`

var ErrRunning = errors.New("Iris већ ради")

// lock makes sure only one Iris measures.
func lock() (free func(), err error) {
	name, _ := windows.UTF16PtrFromString(mutexName)
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return nil, ErrRunning
	} else if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

// OnQuit calls f when an installer asks the running Iris to leave.
func OnQuit(f func()) {
	name, _ := windows.UTF16PtrFromString(quitName)
	h, err := windows.CreateEvent(nil, 1, 0, name)
	if h == 0 {
		_ = err
		return
	}
	windows.ResetEvent(h)
	go func() {
		windows.WaitForSingleObject(h, windows.INFINITE)
		f()
	}()
}

// AskToQuit tells the running Iris, if there is one, to leave. It returns false when none runs.
func AskToQuit() bool {
	name, _ := windows.UTF16PtrFromString(quitName)
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h) == nil
}

func Running() bool {
	name, _ := windows.UTF16PtrFromString(mutexName)
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

func lowPriority(on bool) {
	class := uint32(windows.NORMAL_PRIORITY_CLASS)
	if on {
		class = windows.BELOW_NORMAL_PRIORITY_CLASS
	}
	windows.SetPriorityClass(windows.CurrentProcess(), class)
}

// install starts the new installer. It waits for this Iris to leave, replaces it and starts it again.
func install(ctx context.Context, l Link, version string) error {
	p, err := fetch(ctx, l, "iris-setup.exe")
	if err != nil {
		return err
	}
	c := exec.Command(p, "/quiet")
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	return c.Start()
}
