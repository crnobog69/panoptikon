package client

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Before anybody signs in only the system can start a program. A scheduled task does it, as the
// user. Windows gives such a task all the rights of an administrator, even when it is told not to,
// and Iris is in a folder that every program of the user can write to. So the task starts a copy
// that only administrators can change, and that one starts Iris with an ordinary user's rights.

func bootTask() string { return "Iris" + tag }

func schtasks(args ...string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	c := exec.Command(filepath.Join(dir, "schtasks.exe"), args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return c.Run()
}

func BootSet() bool { return schtasks("/query", "/tn", bootTask()) == nil }

// SetBoot makes the system start Iris by itself, or stops it from doing so.
func SetBoot(on bool) error {
	if !on && !BootSet() {
		return nil
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("за ово треба терминал покренут као администратор")
	}
	if !on {
		if schtasks("/delete", "/f", "/tn", bootTask()) != nil {
			return errors.New("Windows није обрисао задатак " + bootTask())
		}
		if safe, err := launcher(); err == nil {
			os.Remove(safe)
			os.Remove(filepath.Dir(safe)) // only if it is empty
		}
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	tray := filepath.Join(filepath.Dir(self), "iris-tray.exe")
	b, err := os.ReadFile(tray)
	if err != nil {
		return errors.New("нема програма " + tray)
	}
	safe, err := launcher()
	if err != nil {
		return err
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(safe), 0o755), os.WriteFile(safe, b, 0o755)); err != nil {
		return err
	}
	f, err := os.CreateTemp("", "iris-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(utf16File(bootXML(safe, tray, userSID())))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if schtasks("/create", "/f", "/tn", bootTask(), "/xml", f.Name()) != nil {
		return errors.New("Windows није прихватио задатак " + bootTask())
	}
	if !Running() {
		return schtasks("/run", "/tn", bootTask())
	}
	return nil
}

// bootXML: S4U means without a password and without anybody signed in.
func bootXML(program, tray, sid string) string {
	var p, t bytes.Buffer
	xml.EscapeText(&p, []byte(program))
	xml.EscapeText(&t, []byte(tray))
	return strings.NewReplacer("{program}", p.String(), "{tray}", t.String(), "{sid}", sid).Replace(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Iris, before anybody signs in</Description></RegistrationInfo>
  <Triggers><BootTrigger><Enabled>true</Enabled></BootTrigger></Triggers>
  <Principals><Principal id="Author"><UserId>{sid}</UserId><LogonType>S4U</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
    <RestartOnFailure><Interval>PT1M</Interval><Count>3</Count></RestartOnFailure>
  </Settings>
  <Actions Context="Author"><Exec><Command>{program}</Command><Arguments>/launch "{tray}"</Arguments></Exec></Actions>
</Task>
`)
}

func utf16File(s string) []byte {
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

func launcher() (string, error) {
	d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	return filepath.Join(d, "Iris"+tag, "iris-boot.exe"), err
}

var createRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")

// Launch starts Iris at boot with the rights that a program has when the user opens it.
func Launch(tray string) error {
	t, err := ordinary()
	if err != nil {
		return err // rather no Iris than one with too many rights
	}
	defer t.Close()
	c := exec.Command(tray, "/boot")
	c.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(t)}
	return c.Start()
}

// ordinary makes the token that UAC would: no administrator, middle integrity, and everything it
// creates belongs to the user, so that the icon can reach it later.
func ordinary() (t windows.Token, err error) {
	var own windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &own); err != nil {
		return 0, err
	}
	defer own.Close()
	const lua = 4
	if r, _, err := createRestrictedToken.Call(uintptr(own), lua, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&t))); r == 0 {
		return 0, err
	}
	defer func() {
		if err != nil {
			t.Close()
		}
	}()
	u, err := own.GetTokenUser()
	if err != nil {
		return t, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;" + u.User.Sid.String() + ")(A;;GA;;;SY)")
	if err != nil {
		return t, err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return t, err
	}
	medium, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err != nil {
		return t, err
	}
	owner := struct{ sid *windows.SID }{u.User.Sid}
	dacl := struct{ acl *windows.ACL }{acl}
	level := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: medium, Attributes: windows.SE_GROUP_INTEGRITY}}
	return t, errors.Join(
		windows.SetTokenInformation(t, windows.TokenOwner, (*byte)(unsafe.Pointer(&owner)), uint32(unsafe.Sizeof(owner))),
		windows.SetTokenInformation(t, windows.TokenDefaultDacl, (*byte)(unsafe.Pointer(&dacl)), uint32(unsafe.Sizeof(dacl))),
		windows.SetTokenInformation(t, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&level)), level.Size()))
}
