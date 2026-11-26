package main

import (
	"flag"
	"github.com/Qingbolan/SoCPool/internal/mockserver"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8091", "listen address")
	truth := flag.String("truth", "mock-truth.jsonl", "truth event log")
	flag.Parse()
	f, e := os.OpenFile(*truth, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		log.Fatal(e)
	}
	defer f.Close()
	resources := map[string]string{}
	for _, letter := range []string{"A", "B", "C", "D"} {
		if key := os.Getenv("MOCK_UPSTREAM_KEY_" + letter); key != "" {
			resources["Bearer "+key] = "mock-resource-" + strings.ToLower(letter)
		}
	}
	s := &http.Server{Addr: *addr, Handler: mockserver.New(f).WithResources(resources).Handler(), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10}
	log.Fatal(s.ListenAndServe())
}
