package client

import (
	"encoding/xml"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestBootXML(t *testing.T) {
	s := bootXML(`C:\Program Files\Iris\iris-boot.exe`, `C:\Users\A & B\iris-tray.exe`, "S-1-5-21-1")
	var v struct {
		Command string `xml:"Actions>Exec>Command"`
		Args    string `xml:"Actions>Exec>Arguments"`
		Level   string `xml:"Principals>Principal>RunLevel"`
		Logon   string `xml:"Principals>Principal>LogonType"`
	}
	if err := xml.Unmarshal([]byte(strings.Replace(s, "UTF-16", "UTF-8", 1)), &v); err != nil {
		t.Fatal(err)
	}
	// the program that the system starts must be where only an administrator can write
	if v.Command != `C:\Program Files\Iris\iris-boot.exe` || v.Args != `/launch "C:\Users\A & B\iris-tray.exe"` || v.Level != "LeastPrivilege" || v.Logon != "S4U" {
		t.Errorf("%+v", v)
	}
}

func TestTakeOver(t *testing.T) {
	tag = "Test"
	defer func() { tag, Boot = "", false }()
	free, err := lock()
	if err != nil {
		t.Fatal(err)
	}
	var end func()
	gone := make(chan bool)
	end, err = StartBoot(func() { free(); end(); close(gone) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock(); err != ErrRunning || !BootRunning() || !Running() {
		t.Fatalf("two at once: %v", err)
	}
	TakeOver()
	select {
	case <-gone:
	case <-time.After(time.Second):
		t.Fatal("it did not leave")
	}
	again, err := lock()
	if err != nil {
		t.Fatal(err)
	}
	again()
	if BootRunning() || Running() {
		t.Error("still held")
	}
}

// The GitHub runner is an administrator, so there this shows that the rights are really gone.
func TestOrdinary(t *testing.T) {
	x, err := ordinary()
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	admins, _ := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	groups, err := x.GetTokenGroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups.AllGroups() {
		if g.Sid.Equals(admins) && g.Attributes&windows.SE_GROUP_ENABLED != 0 {
			t.Error("still an administrator")
		}
	}
	dir, _ := windows.GetSystemDirectory()
	c := exec.Command(filepath.Join(dir, "whoami.exe"), "/all")
	c.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(x)}
	b, err := c.CombinedOutput()
	if err != nil || !strings.Contains(string(b), "S-1-16-8192") || !strings.Contains(string(b), "SeShutdownPrivilege") || strings.Contains(string(b), "SeDebugPrivilege") {
		t.Errorf("%v %s", err, b)
	}
}
