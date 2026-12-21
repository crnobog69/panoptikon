// build makes everything a release holds, for every system, from any system:
//
//	go run ./tools/build -version v0.1.0
//
// dist/iris-setup.exe, dist/iris-linux.tar.gz, dist/argus-linux-{amd64,arm64}.tar.gz and
// dist/SHA256SUMS. Argus carries Iris in its own folder and hands it to new devices.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

type entry struct {
	name, from string
	mode       int64
}

func main() {
	log.SetFlags(0)
	v := flag.String("version", "", "version, such as v0.1.0")
	out := flag.String("out", "dist", "folder for the finished files")
	flag.Parse()
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(*v) {
		log.Fatal("-version must look like v0.1.0")
	}
	start := time.Now()
	tmp, err := os.MkdirTemp("", "panoptikon-build-")
	check(err)
	defer os.RemoveAll(tmp)
	check(os.MkdirAll(*out, 0o755))
	in := func(n string) string { return filepath.Join(tmp, n) }
	iris, argus := "-X panoptikon/iris/client.Version="+*v, "-X main.version="+*v

	const cmds = "iris/cmd/"
	files := cmds + "iris-setup/files/"
	check(resource(cmds+"iris/rsrc_windows_amd64.syso", "Iris", *v, "iris.exe"))
	check(resource(cmds+"iris-tray/rsrc_windows_amd64.syso", "Iris", *v, "iris-tray.exe"))
	check(resource(cmds+"iris-setup/rsrc_windows_amd64.syso", "Iris, инсталација", *v, "iris-setup.exe"))

	together(
		func() error { return compile("windows", "amd64", files+"iris.exe", iris, "./iris/cmd/iris") },
		func() error {
			return compile("windows", "amd64", files+"iris-tray.exe", iris+" -H windowsgui", "./iris/cmd/iris-tray")
		},
		func() error { return compile("linux", "amd64", in("iris-amd64"), iris, "./iris/cmd/iris") },
		func() error { return compile("linux", "arm64", in("iris-arm64"), iris, "./iris/cmd/iris") },
		func() error { return compile("linux", "amd64", in("argus-amd64"), argus, "./argus") },
		func() error { return compile("linux", "arm64", in("argus-arm64"), argus, "./argus") },
	)
	setup, linux := filepath.Join(*out, "iris-setup.exe"), filepath.Join(*out, "iris-linux.tar.gz")
	together(
		func() error {
			return compile("windows", "amd64", setup, iris+" -H windowsgui", "./iris/cmd/iris-setup")
		},
		func() error {
			return pack(linux, []entry{{"install.sh", "iris/linux-install.sh", 0o755}, {"iris-amd64", in("iris-amd64"), 0o755}, {"iris-arm64", in("iris-arm64"), 0o755}})
		},
	)
	check(sums(in("SHA256SUMS"), setup, linux))
	made := []string{setup, linux}
	jobs := []func() error{}
	for _, arch := range []string{"amd64", "arm64"} {
		p := filepath.Join(*out, "argus-linux-"+arch+".tar.gz")
		made = append(made, p)
		jobs = append(jobs, func() error {
			return pack(p, []entry{{"argus", in("argus-" + arch), 0o755}, {"iris/iris-setup.exe", setup, 0o644}, {"iris/iris-linux.tar.gz", linux, 0o644}, {"iris/SHA256SUMS", in("SHA256SUMS"), 0o644}})
		})
	}
	together(jobs...)
	check(sums(filepath.Join(*out, "SHA256SUMS"), made...))
	for _, p := range made {
		st, err := os.Stat(p)
		check(err)
		fmt.Printf("%6.1f MB  %s\n", float64(st.Size())/1e6, p)
	}
	fmt.Printf("%s in %.0f s\n", *v, time.Since(start).Seconds())
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func together(jobs ...func() error) {
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Go(func() { errs[i] = j() })
	}
	wg.Wait()
	for _, err := range errs {
		check(err)
	}
}

func compile(system, arch, to, flags, pkg string) error {
	c := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w "+flags, "-o", to, pkg)
	c.Env = append(os.Environ(), "GOOS="+system, "GOARCH="+arch, "CGO_ENABLED=0")
	if b, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("%s for %s/%s: %w\n%s", pkg, system, arch, err, b)
	}
	return nil
}

// resource writes what Windows shows about a program: icon, name, version; and the manifest
// that keeps it from asking for administrator rights.
func resource(to, title, v, file string) error {
	f, err := os.Open("iris/cmd/iris-tray/iris.ico")
	if err != nil {
		return err
	}
	defer f.Close()
	ico, err := winres.LoadICO(f)
	if err != nil {
		return err
	}
	rs := &winres.ResourceSet{}
	if err := rs.SetIcon(winres.ID(1), ico); err != nil {
		return err
	}
	rs.SetManifest(winres.AppManifest{ExecutionLevel: winres.AsInvoker, DPIAwareness: winres.DPIPerMonitorV2, UseCommonControlsV6: true, Compatibility: winres.Win10AndAbove})
	n := strings.TrimPrefix(v, "v")
	vi := version.Info{}
	vi.SetFileVersion(n)
	vi.SetProductVersion(n)
	for k, s := range map[string]string{version.ProductName: "Panoptikon", version.FileDescription: title, version.CompanyName: "crnobog69", version.OriginalFilename: file, version.FileVersion: n, version.ProductVersion: n} {
		if err := vi.Set(version.LangDefault, k, s); err != nil {
			return err
		}
	}
	rs.SetVersionInfo(vi)
	o, err := os.Create(to)
	if err != nil {
		return err
	}
	return errors.Join(rs.WriteObject(o, winres.ArchAMD64), o.Close())
}

func pack(to string, list []entry) error {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	t := tar.NewWriter(z)
	for _, e := range list {
		data, err := os.ReadFile(e.from)
		if err != nil {
			return err
		}
		if strings.HasSuffix(e.name, ".sh") {
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		}
		if err := t.WriteHeader(&tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(data)), ModTime: time.Now(), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := t.Write(data); err != nil {
			return err
		}
	}
	if err := errors.Join(t.Close(), z.Close()); err != nil {
		return err
	}
	return os.WriteFile(to, b.Bytes(), 0o644)
}

func sums(to string, files ...string) error {
	var b strings.Builder
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%x  %s\n", h.Sum(nil), filepath.Base(p))
	}
	return os.WriteFile(to, []byte(b.String()), 0o644)
}
