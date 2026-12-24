//go:build staging

package stagingcheck

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// startPublicCaddy starts a Caddy of the test's own, from the image local
// staging's runs, on the set of files a public environment gets, with local
// staging's address for its name. Its HTTPS port alone is published, on a
// free loopback port, whose address it returns. It is removed when the test
// ends.
func startPublicCaddy(t *testing.T) (name, address string) {
	t.Helper()
	image := strings.TrimSpace(mustDocker(t, "inspect", "--format", "{{.Config.Image}}",
		runningContainer(t, caddyService)))

	token := filepath.Join(t.TempDir(), "cloudflare_api_token")
	if err := os.WriteFile(token, []byte(strings.Repeat("a", 40)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Readable by Caddy's user whatever the umask.
	if err := os.Chmod(token, 0o644); err != nil { //nolint:gosec // a made-up token
		t.Fatal(err)
	}

	suffix, err := randomHex(4)
	if err != nil {
		t.Fatal(err)
	}
	name = "nommie-stagingcheck-hsts-" + suffix
	args := []string{
		"run", "--detach", "--name", name,
		"--publish", "127.0.0.1::8443",
		"--env", "SITE_ADDRESS=" + siteURL,
		"--volume", token + ":/run/secrets/cloudflare_api_token:ro",
	}
	folder := filepath.Join(repoRoot(t), "deploy")
	for _, file := range []struct{ source, loaded string }{
		{"Caddyfile", "Caddyfile"},
		{"dynamic-dns.manual", "dynamic-dns"},
		{"grafana-site.public", "grafana-site"},
		{"hsts.public", "hsts"},
	} {
		args = append(args, "--volume", filepath.Join(folder, file.source)+":/etc/caddy/"+file.loaded+":ro")
	}
	args = append(args, image, "caddy", "run", "--adapter", "caddyfile", "--config", "/etc/caddy/Caddyfile")

	// Before the run, which may leave a container behind when it fails.
	t.Cleanup(func() {
		out, err := docker(30*time.Second, "rm", "--force", "--volumes", name)
		if err != nil && !strings.Contains(out, "No such container") {
			t.Errorf("removing %s: %v\n%s", name, err, out)
		}
	})
	mustDocker(t, args...)

	out, err := docker(30*time.Second, "port", name, "8443/tcp")
	if err != nil {
		logs, _ := docker(10*time.Second, "logs", name)
		t.Fatalf("the port of %s: %v\n%s\nits log:\n%s", name, err, out, logs)
	}
	return name, strings.TrimSpace(strings.Split(strings.TrimSpace(out), "\n")[0])
}

func TestPublicSetSendsHSTSForAYear(t *testing.T) {
	name, address := startPublicCaddy(t)

	// The site's own name, so that Caddy picks its certificate and site, with
	// the connection made to the test's container.
	transport := newTransport()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	get := func(path string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, siteURL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp, nil
	}

	deadline := time.Now().Add(30 * time.Second)
	for {
		_, err := get("/")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			logs, _ := docker(10*time.Second, "logs", name)
			t.Fatalf("no answer from %s within 30s: %v\nits log:\n%s", name, err, logs)
		}
		time.Sleep(200 * time.Millisecond)
	}

	// Exactly this value, so neither includeSubDomains nor preload.
	want := []string{"max-age=31536000"}
	for _, path := range []string{"/", "/games/1", "/assets/no-such-file-0123456789.js", "/healthz"} {
		resp, err := get(path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		if got := resp.Header.Values(hstsHeader); !slices.Equal(got, want) {
			t.Errorf("GET %s: %s is %q, want %q, once", path, hstsHeader, got, want)
		}
	}
}
