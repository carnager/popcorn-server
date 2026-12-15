// Disposable standalone profiles for browser tests only.
package main

import (
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"popcorn/internal/caramel/server"
	"popcorn/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18098", "test address")
	proxy := flag.Bool("proxy", false, "simulate a reverse proxy")
	flag.Parse()
	db, err := server.Open(":memory:")
	if err != nil {
		log.Fatal(err)
	}
	files, err := fs.Sub(web.Files, "caramel-dist")
	if err != nil {
		log.Fatal(err)
	}
	h := server.NewHandler(db, files, os.Getenv("TMDB_READ_TOKEN"))
	if *proxy {
		h, err = server.BehindProxy(h, files, "/caramel")
		if err != nil {
			log.Fatal(err)
		}
	}
	log.Fatal(http.ListenAndServe(*addr, h))
}
