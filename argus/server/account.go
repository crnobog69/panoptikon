package server

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// The account says who the report is from. The name, the customer numbers and the towns are
// in config.json; the signature is a picture of its own next to it. There is no password:
// whoever can open the page can use it.

func (s *Server) signaturePath() string { return filepath.Join(s.opt.Data, "signature.png") }

func (s *Server) signature() []byte { b, _ := os.ReadFile(s.signaturePath()); return b }

func (s *Server) account(c *Config) M {
	places := M{}
	for _, l := range c.Locations {
		places[l.ID] = M{"number": l.Customer, "town": l.Town}
	}
	_, err := os.Stat(s.signaturePath())
	return M{"name": c.Account, "places": places, "signature": err == nil}
}

func (s *Server) signaturePNG(w http.ResponseWriter, r *http.Request) {
	b := s.signature()
	if len(b) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// apiSignature takes what was drawn on the page; nothing drawn means no signature.
func (s *Server) apiSignature(r *http.Request) (any, error) {
	var p struct{ PNG string }
	if err := input(r, &p); err != nil {
		return nil, err
	}
	if p.PNG == "" {
		if err := os.Remove(s.signaturePath()); err != nil && !os.IsNotExist(err) {
			return nil, errors.New("потпис није обрисан")
		}
		return M{"ok": true}, nil
	}
	wrong := errors.New("слика потписа није исправна")
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.PNG, "data:image/png;base64,"))
	if err != nil {
		return nil, wrong
	}
	size, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width > 2400 || size.Height > 2400 {
		return nil, wrong
	}
	from, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, wrong
	}
	// written anew in the one form the PDF surely understands
	to := image.NewNRGBA(image.Rect(0, 0, size.Width, size.Height))
	draw.Draw(to, to.Bounds(), from, from.Bounds().Min, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, to); err != nil {
		return nil, err
	}
	tmp := s.signaturePath() + ".new"
	if err := os.WriteFile(tmp, out.Bytes(), 0o600); err != nil {
		return nil, errors.New("потпис није сачуван")
	}
	return M{"ok": true}, os.Rename(tmp, s.signaturePath())
}
