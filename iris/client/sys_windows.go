package client

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Iris may run before anybody signs in, in another session than the icon, so the names are
// global; the user in them keeps two people on one computer apart.
func name(kind string) string { return `Global\Iris` + tag + kind + "-" + userSID() }

// what versions up to v0.1.10 used; the installer still has to find those
const oldRunning, oldQuit = `Local\IrisRunning`, `Local\IrisQuit`

func userSID() string {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return ""
	}
	return u.User.Sid.String()
}

var ErrRunning = errors.New("Iris већ ради")

// Boot is set in the Iris that the system started, before anybody signed in.
var Boot bool

func hold(name string) (free func(), err error) {
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateMutex(nil, false, n)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, ErrRunning
	} else if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

func held(name string) bool {
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, n)
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED) // it is there, only not ours to open
	}
	windows.CloseHandle(h)
	return true
}

func hear(name string, f func()) {
	n, _ := windows.UTF16PtrFromString(name)
	h, _ := windows.CreateEvent(nil, 1, 0, n)
	if h == 0 {
		return
	}
	windows.ResetEvent(h)
	go func() {
		windows.WaitForSingleObject(h, windows.INFINITE)
		f()
	}()
}

func call(name string) bool {
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, n)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h) == nil
}

// lock makes sure only one Iris measures.
func lock() (free func(), err error) { return hold(name("Running")) }

// OnQuit calls f when an installer asks the running Iris to leave.
func OnQuit(f func()) { hear(name("Quit"), f) }

// AskToQuit tells the running Iris, whichever it is, to leave.
func AskToQuit() {
	call(name("Quit"))
	call(name("BootQuit"))
	if tag == "" {
		call(oldQuit)
	}
}

func Running() bool { return held(name("Running")) || tag == "" && held(oldRunning) }

// StartBoot marks this Iris as the one the system started. It calls f when somebody signed in
// and the icon wants to take over, or when an installer asks.
func StartBoot(f func()) (end func(), err error) {
	Boot = true
	end, err = hold(name("Boot"))
	if err == nil {
		hear(name("BootQuit"), f)
	}
	return end, err
}

func BootRunning() bool { return held(name("Boot")) }

// TakeOver asks the Iris that the system started to leave and waits for it. What it has not sent
// yet is on the disk; a countdown that it was in the middle of stops, because somebody is here.
func TakeOver() {
	for range 50 {
		if !BootRunning() {
			return
		}
		call(name("BootQuit"))
		time.Sleep(200 * time.Millisecond)
	}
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
	args := []string{"/quiet"}
	if Boot {
		args = append(args, "/boot") // nobody is signed in, so there is no place for the icon
	}
	c := exec.Command(p, args...)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	return c.Start()
}

// systemOff closes every program by force, so none can keep the machine on while nobody is there;
// the warning before it is the time to save. Without "/hybrid" it is a full shutdown, from which
// a network card can wake the machine.
func systemOff() error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	c := exec.Command(filepath.Join(dir, "shutdown.exe"), offArgs...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := c.Run(); err != nil {
		return errors.New("Windows није прихватио наредбу")
	}
	return nil
}

var offArgs = []string{"/s", "/f", "/t", "0"}

var messageBoxTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxTimeoutW")

// systemWarn shows a window for as long as the countdown lasts and tells whether Cancel was pressed.
func systemWarn(d time.Duration) (cancel bool) {
	if Boot {
		return false // nobody to see it
	}
	text, _ := windows.UTF16PtrFromString("Argus гаси овај рачунар за један минут. Сачувај шта радиш, програми се затварају на силу.\n\nCancel отказује гашење.")
	title, _ := windows.UTF16PtrFromString("Iris")
	r, _, _ := messageBoxTimeout.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)),
		windows.MB_OKCANCEL|windows.MB_ICONWARNING|windows.MB_TOPMOST|windows.MB_SETFOREGROUND, 0, uintptr(d.Milliseconds()))
	return r == 2 // IDCANCEL
}
