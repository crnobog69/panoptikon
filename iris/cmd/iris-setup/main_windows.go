// iris-setup installs Iris for the current user, without administrator rights: the programs,
// the PATH entry for the terminal, starting with Windows and an entry in Apps. The same file
// updates (/quiet) and removes (/uninstall) it.
package main

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"panoptikon/iris/client"
)

//go:embed files
var files embed.FS

const (
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	appKey    = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Iris`
	setupName = "iris-setup.exe"
)

func main() {
	quiet, remove, dry, boot := false, false, false, false
	for _, a := range os.Args[1:] {
		switch strings.ToLower(strings.TrimLeft(a, "/-")) {
		case "quiet":
			quiet = true
		case "uninstall":
			remove = true
		case "boot": // asked by the Iris that runs before anybody signs in
			boot = true
		case "files-only": // for tests: no registry, no start
			dry = true
		}
	}
	local, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		fail(quiet, err)
	}
	dir := filepath.Join(local, "Programs", "Iris")
	if d := os.Getenv("IRIS_DIR"); d != "" {
		dir = d
	}
	if remove {
		if quiet || ask("Уклонити Iris са овог рачунара?") {
			if err := uninstall(dir); err != nil {
				fail(quiet, err)
			}
			tell(quiet, "Iris је уклоњен.")
		}
		return
	}
	if err := install(dir, dry, boot); err != nil {
		fail(quiet, err)
	}
	if _, linked := client.LoadLink(); linked {
		tell(quiet, "Iris је инсталиран и већ је повезан са Argus-ом.")
		return
	}
	tell(quiet, "Iris је инсталиран.\n\nОтвори нов терминал и покрени команду са стране Додај уређај:\n\niris connect …")
}

func install(dir string, dry, boot bool) error {
	leave(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	list, _ := files.ReadDir("files") // the build puts the programs there
	for _, f := range list {
		if !strings.HasSuffix(f.Name(), ".exe") {
			continue
		}
		b, err := files.ReadFile("files/" + f.Name())
		if err != nil {
			return err
		}
		if err := put(filepath.Join(dir, f.Name()), b); err != nil {
			return err
		}
	}
	if self, err := os.Executable(); err == nil {
		if b, err := os.ReadFile(self); err == nil && !strings.EqualFold(self, filepath.Join(dir, setupName)) {
			if err := put(filepath.Join(dir, setupName), b); err != nil {
				return err
			}
		}
	}
	if dry {
		return nil
	}
	tray := filepath.Join(dir, "iris-tray.exe")
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	k.SetStringValue("Iris", `"`+tray+`"`)
	k.Close()
	if k, _, err = registry.CreateKey(registry.CURRENT_USER, appKey, registry.SET_VALUE); err == nil {
		setup := `"` + filepath.Join(dir, setupName) + `"`
		for n, v := range map[string]string{"DisplayName": "Iris", "DisplayVersion": strings.TrimPrefix(client.Version, "v"), "Publisher": "crnobog69", "InstallLocation": dir,
			"DisplayIcon": tray, "UninstallString": setup + " /uninstall", "QuietUninstallString": setup + " /uninstall /quiet"} {
			k.SetStringValue(n, v)
		}
		k.SetDWordValue("NoModify", 1)
		k.SetDWordValue("NoRepair", 1)
		k.Close()
	}
	if err := path(func(p []string) []string {
		if slices.ContainsFunc(p, func(x string) bool { return strings.EqualFold(strings.TrimRight(x, `\`), dir) }) {
			return p
		}
		return append(p, dir)
	}); err != nil {
		return err
	}
	if boot {
		return exec.Command(tray, "/boot").Start()
	}
	return exec.Command(tray).Start()
}

func uninstall(dir string) error {
	client.SetBoot(false) // without administrator rights the task stays, with nothing to start
	leave(dir)
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		k.DeleteValue("Iris")
		k.Close()
	}
	registry.DeleteKey(registry.CURRENT_USER, appKey)
	path(func(p []string) []string {
		return slices.DeleteFunc(p, func(x string) bool { return strings.EqualFold(strings.TrimRight(x, `\`), dir) })
	})
	for _, n := range []string{"iris.exe", "iris-tray.exe", "iris.exe.old", "iris-tray.exe.old"} {
		os.Remove(filepath.Join(dir, n))
	}
	// this file is running, so Windows removes it, and the empty folder, once it ends
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `cmd.exe /c ping -n 3 127.0.0.1 >nul & del "` + filepath.Join(dir, setupName) + `" & rmdir "` + dir + `"`}
	c.Dir = os.TempDir()
	return c.Start()
}

// leave asks the running Iris to end and waits until its files are free.
func leave(dir string) {
	if !client.Running() {
		return
	}
	client.AskToQuit()
	for range 50 {
		if !client.Running() {
			time.Sleep(300 * time.Millisecond)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	end(filepath.Join(dir, "iris-tray.exe"))
}

// end stops the program at this path, and only that one.
func end(path string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, e.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil && strings.EqualFold(windows.UTF16ToString(buf[:n]), path) {
			windows.TerminateProcess(h, 0)
			windows.WaitForSingleObject(h, 3000)
		}
		windows.CloseHandle(h)
	}
}

// put writes a file; a program still in use is moved aside first, which Windows allows.
func put(p string, b []byte) error {
	os.Remove(p + ".old")
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(p, p+".old"); err != nil {
			return err
		}
	}
	return os.WriteFile(p, b, 0o755)
}

// path changes the user's PATH and keeps its kind and everything else in it.
func path(change func([]string) []string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	old, kind, err := k.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err // never write over a PATH that could not be read
	}
	parts := []string{}
	if old != "" {
		parts = strings.Split(strings.TrimRight(old, ";"), ";")
	}
	now := strings.Join(change(slices.Clone(parts)), ";")
	if now == strings.Join(parts, ";") {
		return nil
	}
	if kind == registry.EXPAND_SZ || old == "" {
		err = k.SetExpandStringValue("Path", now)
	} else {
		err = k.SetStringValue("Path", now)
	}
	if err != nil {
		return err
	}
	env, _ := windows.UTF16PtrFromString("Environment")
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(0xffff, 0x1a, 0, uintptr(unsafe.Pointer(env)), 2, 2000, 0)
	return nil
}

func box(text string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("Iris")
	r, _ := windows.MessageBox(0, t, c, flags)
	return r
}

func tell(quiet bool, text string) {
	if !quiet {
		box(text, windows.MB_OK|windows.MB_ICONINFORMATION)
	}
}

func ask(text string) bool { return box(text, windows.MB_YESNO|windows.MB_ICONQUESTION) == 6 }

func fail(quiet bool, err error) {
	if quiet {
		fmt.Fprintln(os.Stderr, err)
	} else {
		box("Инсталација није успела:\n\n"+err.Error(), windows.MB_OK|windows.MB_ICONERROR)
	}
	os.Exit(1)
}
