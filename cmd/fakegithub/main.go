// Command fakegithub serves the fake GitHub API used by the browser tests.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"

	"octoview/internal/fakegithub"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9090", "listen address")
	flag.Parse()
	_, port, err := net.SplitHostPort(*addr)
	if err != nil {
		log.Fatal(err)
	}
	fake := fakegithub.New()
	// A different host name than the API, as on GitHub.
	fake.LogBase = "http://localhost:" + port
	log.Fatal(http.ListenAndServe(*addr, fake))
}
