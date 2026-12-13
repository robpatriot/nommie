// Command fakeidp serves the fake identity provider on every address of its
// container, for the Swarm spike alone. Unlike cmd/fakeidp it does not
// insist on loopback: the backends reach it over the stack's network.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/robpatriot/nommie/internal/fakeidp"
)

func main() {
	provider, err := fakeidp.New("http://fakeidp:8091", fakeidp.Client{
		ID:          "nommie-spike",
		Secret:      "nommie-spike-secret",
		RedirectURL: "https://localhost:8443/api/auth/callback",
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeidp:", err)
		os.Exit(1)
	}
	srv := &http.Server{Addr: ":8091", Handler: provider, ReadHeaderTimeout: 10 * time.Second}
	fmt.Println("fake identity provider at http://fakeidp:8091")
	fmt.Fprintln(os.Stderr, srv.ListenAndServe())
	os.Exit(1)
}
