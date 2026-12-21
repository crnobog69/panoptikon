package report

import (
	"bytes"
	"image"
	"image/png"
	"regexp"
	"testing"
	"time"
)

// The time in the properties says its zone, and the table of contents still points where it did.
func TestZone(t *testing.T) {
	out, err := Write(Report{Number: "1"})
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`/CreationDate\(D:(\d{14})Z\)\n/ModDate\(D:(\d{14})Z\)`).FindSubmatch(out)
	if m == nil {
		t.Fatal("no zone in the properties")
	}
	at, err := time.Parse("20060102150405", string(m[1]))
	if d := time.Since(at); err != nil || d < 0 || d > time.Minute {
		t.Errorf("made at %s, %v", m[1], err)
	}
	x := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(out)
	if x == nil {
		t.Fatal("no startxref")
	}
	n := 0
	for _, c := range x[1] {
		n = n*10 + int(c-'0')
	}
	if n >= len(out) || !bytes.HasPrefix(out[n:], []byte("xref")) {
		t.Error("startxref points somewhere else")
	}
}

func TestSignature(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 300, 100)))
	for what, r := range map[string]Report{"empty": {}, "signed": {Signed: "Београд, 21.12.2026.", Signature: b.Bytes()}} {
		out, err := Write(r)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if has := bytes.Contains(out, []byte("/Subtype /Image")); has != (what == "signed") {
			t.Errorf("%s: a picture in it: %v", what, has)
		}
	}
}
