// Argus measures the connection of the machine it runs on, collects what Iris measures on
// other machines and shows it all on a web page.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata"

	"panoptikon/argus/server"
	"panoptikon/shared/update"
	"panoptikon/shared/wire"
)

var (
	version = "dev"
	repo    = "crnobog69/panoptikon"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	exe, _ := os.Executable()
	port, _ := strconv.Atoi(env("ARGUS_PORT", strconv.Itoa(wire.Port)))
	data := flag.String("data", env("ARGUS_DATA", "data"), "folder for the database, config.json and tokens")
	flag.IntVar(&port, "port", port, "port of the web page")
	health := flag.Bool("health", false, "check whether Argus on this machine answers")
	show := flag.Bool("version", false, "print the version")
	flag.Parse()
	switch {
	case *show:
		fmt.Println(version)
		return
	case *health:
		c := http.Client{Timeout: 5 * time.Second}
		r, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
		if err != nil || r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	// A newer version downloaded into the data folder takes over from the one in the image.
	if os.Getenv("ARGUS_STARTED") == "" {
		if bin := update.Installed(*data, version); bin != "" {
			log.Printf("starting %s", bin)
			log.Print(replace(bin, append(os.Environ(), "ARGUS_STARTED=1")))
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := server.New(server.Options{Data: *data, Iris: env("ARGUS_IRIS", filepath.Join(filepath.Dir(exe), "iris")),
		Version: version, Repo: env("ARGUS_REPO", repo), Port: port, Restart: stop}) // Docker starts it again
	if err != nil {
		log.Fatal(err)
	}
	if err := s.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
