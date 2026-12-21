// Package update compares versions, checks downloads and starts a newer Argus that was
// downloaded next to its data.
package update

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Newer tells whether version a is later than b. "dev" is never replaced and never newer.
func Newer(a, b string) bool {
	x, ok := parse(a)
	y, ok2 := parse(b)
	if !ok || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func parse(v string) (n [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return n, false
	}
	for i, p := range parts {
		var err error
		if n[i], err = strconv.Atoi(p); err != nil || n[i] < 0 {
			return n, false
		}
	}
	return n, true
}

// Verify compares a file with its line in a SHA256SUMS list.
func Verify(path, name, sums string) error {
	want := ""
	for _, line := range strings.Split(sums, "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("%s није на списку SHA256SUMS", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return errors.New("преузета датотека није исправна (SHA-256 се не слаже)")
	}
	return nil
}

// Unpack extracts a .tar.gz into dir. Only plain files and folders inside dir are accepted.
func Unpack(path, dir string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for r := tar.NewReader(z); ; {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if !filepath.IsLocal(h.Name) {
			return fmt.Errorf("недозвољена путања %q", h.Name)
		}
		p := filepath.Join(dir, h.Name)
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(p, 0o755)
		case tar.TypeReg:
			if err = os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			var out *os.File
			if out, err = os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode&0o755)); err == nil {
				_, err = io.Copy(out, r)
				err = errors.Join(err, out.Close())
			}
		default:
			err = fmt.Errorf("недозвољена врста датотеке %q", h.Name)
		}
		if err != nil {
			return err
		}
	}
}

// The image carries one Argus and never changes. A newer one lives in <data>/app/<version>,
// named by <data>/app/current. The image's own Argus starts it, and stops trusting it when it
// has failed to stay up three times.
const maxTries = 3

func appDir(data string) string { return filepath.Join(data, "app") }

func readText(p string) string { b, _ := os.ReadFile(p); return strings.TrimSpace(string(b)) }

// Installed is the path of a downloaded Argus that should run instead of version own.
func Installed(data, own string) string {
	app := appDir(data)
	v := readText(filepath.Join(app, "current"))
	if !Newer(v, own) {
		return ""
	}
	bin := filepath.Join(app, v, "argus")
	if _, err := os.Stat(bin); err != nil {
		return ""
	}
	tries, _ := strconv.Atoi(readText(filepath.Join(app, "tries")))
	if tries >= maxTries {
		os.WriteFile(filepath.Join(app, "bad"), []byte(v), 0o644)
		os.Remove(filepath.Join(app, "current"))
		os.Remove(filepath.Join(app, "tries"))
		return ""
	}
	os.WriteFile(filepath.Join(app, "tries"), []byte(strconv.Itoa(tries+1)), 0o644)
	return bin
}

// Healthy is called once Argus has been up for a while. It clears the failed starts and
// removes versions nobody uses.
func Healthy(data, own string) {
	app := appDir(data)
	os.Remove(filepath.Join(app, "tries"))
	list, _ := os.ReadDir(app)
	for _, e := range list {
		if e.IsDir() && e.Name() != own && e.Name() != readText(filepath.Join(app, "current")) {
			os.RemoveAll(filepath.Join(app, e.Name()))
		}
	}
}

// Bad is a version that did not manage to stay up.
func Bad(data string) string { return readText(filepath.Join(appDir(data), "bad")) }

// Install unpacks a checked download and makes it the one to start next.
func Install(data, version, archive string) error {
	if _, ok := parse(version); !ok {
		return fmt.Errorf("%q није исправна верзија", version)
	}
	app := appDir(data)
	dir := filepath.Join(app, version)
	os.RemoveAll(dir)
	if err := Unpack(archive, dir); err != nil {
		os.RemoveAll(dir)
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "argus")); err != nil {
		os.RemoveAll(dir)
		return errors.New("у преузетој датотеци нема програма argus")
	}
	os.Remove(filepath.Join(app, "tries"))
	return os.WriteFile(filepath.Join(app, "current"), []byte(version), 0o644)
}
