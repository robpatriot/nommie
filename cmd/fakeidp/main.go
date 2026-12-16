// Command fakeidp runs the fake identity provider: a sign-in page that signs
// in whoever is typed into it. Point the server at it with OIDC_ISSUER_URL.
//
// It listens on this machine's loopback address only and refuses any other
// unless -beyond-loopback is given: it vouches for anyone, the admin
// included. Listening beyond loopback is acceptable only inside a container
// that serves a site on this machine, where the container's own address is
// not loopback. The server accepts a plain-http provider only for a site on
// this machine, so the provider can never sign anyone in to a public site.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/robpatriot/nommie/internal/fakeidp"
)

// errFlags marks an error in the flags, which the flag package has already
// reported.
var errFlags = errors.New("invalid flags")

func main() {
	srv, issuer, err := newServer(os.Args[1:], os.Stderr)
	switch {
	case errors.Is(err, flag.ErrHelp):
		os.Exit(0)
	case errors.Is(err, errFlags):
		os.Exit(2)
	case err == nil:
		fmt.Println("fake identity provider at", issuer)
		err = srv.ListenAndServe()
	}
	fmt.Fprintln(os.Stderr, "fakeidp:", err)
	os.Exit(1)
}

// newServer reads the flags and returns the server to run, not yet
// listening, and the issuer it answers as.
func newServer(args []string, output io.Writer) (*http.Server, string, error) {
	flags := flag.NewFlagSet("fakeidp", flag.ContinueOnError)
	flags.SetOutput(output)
	addr := flags.String("addr", "localhost:8081", "host and port to listen on, on loopback unless -beyond-loopback")
	beyondLoopback := flags.Bool("beyond-loopback", false,
		"allow an -addr that is not loopback: only in a container serving a site on this machine")
	issuer := flags.String("issuer", "", "the issuer URL the server is given (default http:// followed by -addr)")
	clientID := flags.String("client-id", "nommie-dev", "the server's GOOGLE_CLIENT_ID")
	clientSecret := flags.String("client-secret", "nommie-dev-secret", "the contents of the file the server's GOOGLE_CLIENT_SECRET_FILE names")
	redirectURL := flags.String("redirect-url", "http://localhost:8080/api/auth/callback/google",
		"the server's PUBLIC_URL followed by /api/auth/callback/google")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, "", err
		}
		return nil, "", fmt.Errorf("%w: %w", errFlags, err)
	}

	if !*beyondLoopback {
		if err := loopback(*addr); err != nil {
			return nil, "", err
		}
	}
	if *issuer == "" {
		*issuer = "http://" + *addr
	}
	provider, err := fakeidp.New(*issuer, fakeidp.Client{ID: *clientID, Secret: *clientSecret, RedirectURL: *redirectURL})
	if err != nil {
		return nil, "", err
	}
	return &http.Server{Addr: *addr, Handler: provider, ReadHeaderTimeout: 10 * time.Second}, *issuer, nil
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
