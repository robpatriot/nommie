// Command fakeidp runs the fake identity provider for local development: a
// sign-in page that signs in whoever is typed into it. Point the server at
// it with OIDC_ISSUER_URL.
//
// It listens on this machine's loopback address only and refuses any other:
// it vouches for anyone, the admin included.
package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/robpatriot/nommie/internal/fakeidp"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fakeidp:", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "localhost:8081", "loopback host and port to listen on")
	clientID := flag.String("client-id", "nommie-dev", "the server's GOOGLE_CLIENT_ID")
	clientSecret := flag.String("client-secret", "nommie-dev-secret", "the server's GOOGLE_CLIENT_SECRET")
	redirectURL := flag.String("redirect-url", "http://localhost:8080/api/auth/callback",
		"the server's PUBLIC_URL followed by /api/auth/callback")
	flag.Parse()

	if err := loopback(*addr); err != nil {
		return err
	}
	issuer := "http://" + *addr
	provider, err := fakeidp.New(issuer, fakeidp.Client{ID: *clientID, Secret: *clientSecret, RedirectURL: *redirectURL})
	if err != nil {
		return err
	}
	fmt.Println("fake identity provider at", issuer)
	srv := &http.Server{Addr: *addr, Handler: provider, ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

// loopback refuses an address that another machine could reach.
func loopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("-addr: %w", err)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return errors.New("-addr must be on localhost: the fake identity provider signs in anyone")
	}
	return nil
}
