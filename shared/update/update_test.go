package update

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"v1.2.3", "v1.2.2", true}, {"v1.10.0", "v1.9.9", true}, {"v1.2.3", "v1.2.3", false}, {"1.0.0", "v0.9.0", true}, {"dev", "v1.0.0", false}, {"v2.0.0", "dev", false}, {"", "v1.0.0", false}} {
		if got := Newer(x.a, x.b); got != x.want {
			t.Errorf("Newer(%s, %s) = %v", x.a, x.b, got)
		}
	}
}

func archive(t *testing.T, name string) string {
	p := filepath.Join(t.TempDir(), "a.tar.gz")
	f, _ := os.Create(p)
	z := gzip.NewWriter(f)
	w := tar.NewWriter(z)
	w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: 2, Typeflag: tar.TypeReg})
	w.Write([]byte("ok"))
	w.Close()
	z.Close()
	f.Close()
	return p
}

func TestInstallAndGiveUp(t *testing.T) {
	data := t.TempDir()
	if err := Install(data, "v1.1.0", archive(t, "argus")); err != nil {
		t.Fatal(err)
	}
	if Installed(data, "v1.1.0") != "" || Installed(data, "v1.2.0") != "" {
		t.Fatal("an older download must not replace a newer image")
	}
	for i := range maxTries {
		if Installed(data, "v1.0.0") == "" {
			t.Fatalf("try %d refused", i)
		}
	}
	if Installed(data, "v1.0.0") != "" || Bad(data) != "v1.1.0" {
		t.Fatal("a version that keeps failing must be dropped")
	}
}

func TestUnpackStaysInside(t *testing.T) {
	for _, name := range []string{"../argus", "/argus", "a/../../argus"} {
		if err := Unpack(archive(t, name), t.TempDir()); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestVerify(t *testing.T) {
	p := archive(t, "argus")
	b, _ := os.ReadFile(p)
	sum := fmt.Sprintf("%x", sha256.Sum256(b))
	if err := Verify(p, "a.tar.gz", sum+"  a.tar.gz\n"); err != nil {
		t.Fatal(err)
	}
	if Verify(p, "a.tar.gz", "00"+sum[2:]+"  a.tar.gz\n") == nil || Verify(p, "b.tar.gz", sum+"  a.tar.gz\n") == nil {
		t.Fatal("a wrong sum passed")
	}
}
