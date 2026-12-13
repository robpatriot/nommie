// Command probe asks a server whether it is ready, for a health check in
// an image with no shell. It exits 0 if GET /readyz answers 2xx, else 1.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"
)

func main() {
	addr := "localhost:8080"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/readyz")
	if err != nil {
		fmt.Fprintln(os.Stderr, "probe:", err)
		os.Exit(1)
	}
	_ = resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		fmt.Fprintln(os.Stderr, "probe: status", resp.StatusCode)
		os.Exit(1)
	}
}
