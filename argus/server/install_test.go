package server

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The commands from the page, run for real by this system's own shell, with stand-ins for
// the programs they install.
func TestInstallCommand(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "argus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	dir := t.TempDir()
	s := &Server{st: st, opt: Options{Iris: dir}}
	m := http.NewServeMux()
	m.HandleFunc("GET /iris/{name}", s.irisFile)
	m.HandleFunc("GET /iris/windows/{code}", s.installScript(installWindows, "iris-setup.exe", `Write-Host '{{text}}'`))
	m.HandleFunc("GET /iris/linux/{code}", s.installScript(installLinux, "iris-linux.tar.gz", `echo '{{text}}'; exit 1`))
	web := httptest.NewServer(m)
	defer web.Close()
	u, _ := url.Parse(web.URL)
	s.opt.Port, _ = strconv.Atoi(u.Port())
	ownAddress = u.Hostname
	defer func() { ownAddress = tailscale }()

	code, err := s.newCode("проба")
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) string {
		r, err := http.Get(web.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	if b := get("/iris/linux/" + code); !strings.Contains(b, "не може да пошаље") {
		t.Errorf("without the files: %q", b)
	}
	if b := get("/iris/windows/20200101-0000"); !strings.Contains(b, "истекла") || strings.Contains(b, "irm") {
		t.Errorf("unknown code: %q", b)
	}

	st.db.Exec(`UPDATE enroll SET state='ok' WHERE code=?`, code)
	if b := get("/iris/linux/" + code); !strings.Contains(b, "већ искоришћена") {
		t.Errorf("used code: %q", b)
	}
	st.db.Exec(`UPDATE enroll SET state='new',created=? WHERE code=?`, time.Now().Add(-codeLife-time.Minute).Unix(), code)
	if b := get("/iris/windows/" + code); !strings.Contains(b, "истекла") {
		t.Errorf("old code: %q", b)
	}
	st.db.Exec(`UPDATE enroll SET created=? WHERE code=?`, time.Now().Unix(), code)

	note := filepath.Join(t.TempDir(), "connected.txt")
	t.Setenv("NOTE", note)
	var out []byte
	line := s.installCommands(code)
	if runtime.GOOS == "windows" {
		fakeSetup(t, filepath.Join(dir, "iris-setup.exe"))
		t.Setenv("IRIS_DIR", t.TempDir())
		// the script, not the line that fetches it: Defender takes a program that starts
		// PowerShell to fetch and run something for a trojan
		if want := "irm " + web.URL + "/iris/windows/" + code + " | iex"; line["windows"] != want {
			t.Errorf("command is %q, want %q", line["windows"], want)
		}
		if b, _ := exec.Command("powershell.exe", "-NoProfile", "-Command", "Get-ExecutionPolicy").Output(); strings.TrimSpace(string(b)) == "Restricted" {
			t.Skip("this Windows does not run script files; GitHub's does")
		}
		file := filepath.Join(t.TempDir(), "install.ps1")
		os.WriteFile(file, []byte("\ufeff"+get("/iris/windows/"+code)), 0o644)
		out, err = exec.Command("powershell.exe", "-NoProfile", "-File", file).CombinedOutput()
	} else {
		fakePackage(t, filepath.Join(dir, "iris-linux.tar.gz"))
		out, err = exec.Command("sh", "-c", line["linux"].(string)).CombinedOutput()
	}
	b, _ := os.ReadFile(note)
	want := code + "-" + u.Host
	if got := strings.TrimSpace(string(b)); err != nil || got != want {
		t.Fatalf("connected with %q, want %q (%v)\n%s", got, want, err, out)
	}
}

func fakePackage(t *testing.T, path string) {
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := gzip.NewWriter(f)
	defer z.Close()
	w := tar.NewWriter(z)
	defer w.Close()
	const script = "printf %s \"$1\" > \"$NOTE\"\n"
	w.WriteHeader(&tar.Header{Name: "install.sh", Mode: 0o755, Size: int64(len(script))})
	io.WriteString(w, script)
}

// As iris-setup.exe it installs itself as iris.exe; as iris.exe it notes the code.
func fakeSetup(t *testing.T, path string) {
	src := filepath.Join(t.TempDir(), "main.go")
	os.WriteFile(src, []byte(`package main

import (
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "connect" {
		os.WriteFile(os.Getenv("NOTE"), []byte(os.Args[2]), 0o644)
		return
	}
	if len(os.Args) != 2 || os.Args[1] != "/quiet" {
		os.Exit(1)
	}
	b, _ := os.ReadFile(os.Args[0])
	os.WriteFile(filepath.Join(os.Getenv("IRIS_DIR"), "iris.exe"), b, 0o755)
}
`), 0o644)
	if b, err := exec.Command("go", "build", "-o", path, src).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
}
