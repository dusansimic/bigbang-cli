// Command fakesite serves the saved fixtures like bigbang.rs. It prints the
// base URL as the first line of stdout.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/dusansimic/bigbang-cli/internal/tools/fakesite"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fakesite:", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:0", "listen address")
	fixtures := flag.String("fixtures", "", "fixture directory (env FAKESITE_FIXTURES, default: testdata/fixtures found from the working directory)")
	fault := flag.String("fault", "", "fault for all requests: 429-once, 503, challenge, slow (env FAKESITE_FAULT)")
	slow := flag.Duration("slow-delay", fakesite.DefaultSlowDelay, "sleep of the slow fault")
	flag.Parse()

	srv, err := fakesite.New(fakesite.Options{
		FixturesDir: *fixtures,
		Addr:        *addr,
		Fault:       *fault,
		SlowDelay:   *slow,
	})
	if err != nil {
		return err
	}
	fmt.Println(srv.URL())

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	srv.Close()
	return nil
}
