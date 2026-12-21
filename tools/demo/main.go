// demo fills a data folder with a week of made-up measurements, to look at the pages without
// waiting a week: go run ./tools/demo -data .tmp/demo && go run ./argus -data .tmp/demo -port 7374
package main

import (
	"flag"
	"log"

	"panoptikon/argus/server"
)

func main() {
	data := flag.String("data", ".tmp/demo", "folder to fill; must not hold a database yet")
	flag.Parse()
	if err := server.Demo(*data); err != nil {
		log.Fatal(err)
	}
}
