package server

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"panoptikon/shared/wire"
)

//go:embed scripts/install.ps1
var installWindows string

//go:embed scripts/install.sh
var installLinux string

var ownAddress = tailscale // tests put another one here

// address is how a new device reaches this Argus: its Tailscale address, with the port when
// asked for or when it is not the usual one. Empty without Tailscale.
func (s *Server) address(port bool) string {
	a := ownAddress()
	if a != "" && (port || s.opt.Port != wire.Port) {
		a += ":" + strconv.Itoa(s.opt.Port)
	}
	return a
}

// installCommands are the lines that install and connect a new device in one go.
func (s *Server) installCommands(code string) M {
	url := "http://" + s.address(true) + "/iris/"
	return M{"windows": `powershell -c "irm ` + url + "windows/" + code + ` | iex"`, "linux": "curl -fsS " + url + "linux/" + code + " | sh"}
}

// installScript answers with the script for one code. Problems come as a script too, one
// that only says what is wrong, since that is what the terminal shows.
func (s *Server) installScript(script, file, failure string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		say := func(text string) { io.WriteString(w, strings.ReplaceAll(failure, "{{text}}", text)+"\n") }
		var state string
		var created int64
		code := r.PathValue("code")
		err := s.st.db.QueryRow(`SELECT state,created FROM enroll WHERE code=?`, code).Scan(&state, &created)
		switch {
		case err != nil || state == "new" && time.Since(time.Unix(created, 0)) > codeLife:
			say("Команда је истекла. Направи нову на страни Додај уређај.")
			return
		case state != "new":
			say("Команда је већ искоришћена. Направи нову на страни Додај уређај.")
			return
		}
		sum, err := fileSum(filepath.Join(s.opt.Iris, file))
		addr := s.address(true)
		if err != nil || addr == "" {
			say("Овај Argus сад не може да пошаље Iris.")
			return
		}
		// code came out of the database, so it holds only digits and a dash
		io.WriteString(w, strings.NewReplacer("{{server}}", addr, "{{sha256}}", sum, "{{code}}", code+"-"+s.address(false)).Replace(script))
	}
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}
