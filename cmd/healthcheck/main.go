// Command healthcheck asks a server whether it is ready, for the container
// health check of an image that has no shell. Its one argument is the host
// and port to ask, localhost:8080 when none is given. It exits 0 when
// GET /readyz answers with a 2xx status, and 1 otherwise.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// timeout bounds the whole request, so that a server that accepts the
// connection and never answers counts as not ready.
const timeout = 3 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stderr, timeout))
}

// run returns the exit status, writing the reason for a failure to stderr.
func run(args []string, stderr io.Writer, timeout time.Duration) int {
	if err := check(address(args), timeout); err != nil {
		_, _ = fmt.Fprintln(stderr, "healthcheck:", err)
		return 1
	}
	return 0
}

// address is the host and port to ask: the one argument, or the backend's
// own port in its container when none is given.
func address(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return "localhost:8080"
}

func check(addr string, timeout time.Duration) error {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get("http://" + addr + "/readyz")
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("GET /readyz answered %d", resp.StatusCode)
	}
	return nil
}
