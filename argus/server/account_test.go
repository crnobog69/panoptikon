package server

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAccount(t *testing.T) {
	c, err := check(`{"account":{"name":"Проба"},"locations":{"bg":{"town":"Београд","isp":{"customer_number":"12-3"}},"km":{}}}`)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{opt: Options{Data: t.TempDir()}}
	a := s.account(c)
	if places := a["places"].(M); a["name"] != "Проба" || a["signature"] != false || places["bg"].(M)["number"] != "12-3" || places["bg"].(M)["town"] != "Београд" || places["km"].(M)["town"] != "" {
		t.Fatalf("%+v", a)
	}

	send := func(b []byte) error {
		text := ""
		if b != nil {
			text = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		}
		_, err := s.apiSignature(httptest.NewRequest("POST", "/", strings.NewReader(`{"PNG":"`+text+`"}`)))
		return err
	}
	drawn := func(w, h int) []byte {
		i := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Transparent, color.Black})
		i.SetColorIndex(1, 1, 1)
		var b bytes.Buffer
		png.Encode(&b, i)
		return b.Bytes()
	}
	for what, b := range map[string][]byte{"not a picture": []byte("<svg/>"), "too big": drawn(2401, 10), "cut in half": drawn(60, 40)[:70]} {
		if send(b) == nil {
			t.Errorf("%s was taken", what)
		}
	}
	if s.account(c)["signature"] != false {
		t.Fatal("a bad picture was kept")
	}
	if err := send(drawn(60, 40)); err != nil {
		t.Fatal(err)
	}
	if i, err := png.Decode(bytes.NewReader(s.signature())); err != nil || i.Bounds().Dx() != 60 || s.account(c)["signature"] != true {
		t.Fatalf("%v %v", i, err)
	}
	if err := send(nil); err != nil || s.account(c)["signature"] != false {
		t.Fatalf("not removed: %v", err)
	}
	if err := send(nil); err != nil {
		t.Fatalf("removing twice: %v", err)
	}
	if left, _ := os.ReadDir(s.opt.Data); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}
