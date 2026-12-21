package report

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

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
