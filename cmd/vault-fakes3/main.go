// Command vault-fakes3 runs an in-memory R2 stand-in on 127.0.0.1 for
// testing sync without a real bucket. Development only.
package main

import (
	"flag"
	"log"
	"net/http"

	"vault/internal/remote"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9900", "listen address (loopback)")
	flag.Parse()
	log.Printf("fake R2 on http://%s (bucket name: anything)", *addr)
	log.Fatal(http.ListenAndServe(*addr, remote.NewFakeS3()))
}
