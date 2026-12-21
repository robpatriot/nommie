//go:build staging && monitoring

package stagingcheck

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	monStack   = "nommie-local-monitoring"
	monNetwork = monStack + "_default"
	monLoki    = monStack + "_loki"
	monAlloy   = monStack + "_alloy"
	monGrafana = monStack + "_grafana"
	// monGrafanaNetwork is the network Caddy shares with Grafana, of
	// neither stack.
	monGrafanaNetwork = "nommie-local-grafana"
	grafanaURL        = "https://grafana.localhost:8443"
	// grafanaEmail is the one email allowed into Grafana on local staging.
	grafanaEmail = "admin@example.test"
)

// TestMain leaves local staging as it found it: monitoring stopped and its
// volumes removed, so that a later run starts from nothing. The network
// shared with Caddy stays, since the running site is on it, and so does
// Grafana's throwaway client secret, as scripts/staging down keeps the
// site's.
func TestMain(m *testing.M) {
	code := m.Run()
	root, err := filepath.Abs("../..")
	if err == nil {
		cmd := exec.Command(filepath.Join(root, "deploy", "scripts", "monitoring"), "local", "down")
		cmd.WaitDelay = 5 * time.Second
		_, _ = cmd.CombinedOutput()
	}
	_, _ = docker(time.Minute, "volume", "rm", monStack+"_loki-data", monStack+"_alloy-data", monStack+"_grafana-data")
	os.Exit(code)
}

type monResult struct {
	stdout, stderr string
	code           int
}

func (r monResult) all() string { return r.stdout + r.stderr }

// runMonitoring runs deploy/scripts/monitoring with the arguments, within the
// limit. code is -1 when the command could not run or was cut off.
func runMonitoring(t *testing.T, limit time.Duration, args ...string) monResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(repoRoot(t), "deploy", "scripts", "monitoring"), args...)
	cmd.Dir = repoRoot(t)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	r := monResult{stdout: out.String(), stderr: errOut.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	default:
		r.code = -1
	}
	return r
}

// monUp brings monitoring up, failing the test when that does not exit 0.
func monUp(t *testing.T) {
	t.Helper()
	r := runMonitoring(t, 4*time.Minute, "local", "up")
	if r.code != 0 {
		t.Fatalf("deploy/scripts/monitoring local up exited %d:\n%s", r.code, r.all())
	}
}

func monDown(t *testing.T) {
	t.Helper()
	r := runMonitoring(t, 3*time.Minute, "local", "down")
	if r.code != 0 {
		t.Fatalf("deploy/scripts/monitoring local down exited %d:\n%s", r.code, r.all())
	}
}

// monitoringFile reads a file of deploy/.
func monitoringFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// lokiVersion is the tag of Loki's image in deploy/monitoring.yaml, which is
// also the version of logcli.
func lokiVersion(t *testing.T) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^\s*image:\s*grafana/loki:(\S+)\s*$`).FindStringSubmatch(monitoringFile(t, "monitoring.yaml"))
	if m == nil {
		t.Fatal("no grafana/loki image in deploy/monitoring.yaml")
	}
	return m[1]
}

// alloyImage is the image of Alloy in deploy/monitoring.yaml, which holds
// bash and is on the host once monitoring has been up.
func alloyImage(t *testing.T) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^\s*image:\s*(grafana/alloy:\S+)\s*$`).FindStringSubmatch(monitoringFile(t, "monitoring.yaml"))
	if m == nil {
		t.Fatal("no grafana/alloy image in deploy/monitoring.yaml")
	}
	return m[1]
}

// logcli runs logcli itself, in a container on monitoring's network, and
// returns its standard output.
func logcli(t *testing.T, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	full := []string{"run", "--rm", "--quiet", "--network", monNetwork,
		"grafana/logcli:" + lokiVersion(t), "--addr=http://loki:3100", "-q"}
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "docker", full...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("logcli %s: %w\n%s", strings.Join(args, " "), err, errOut.String())
	}
	return out.String(), nil
}

// monEntry is a line of `logs --output=jsonl --include-common-labels`.
type monEntry struct {
	Labels    map[string]string `json:"labels"`
	Line      string            `json:"line"`
	Timestamp string            `json:"timestamp"`
}

// queryEntries asks Loki, through deploy/scripts/monitoring logs, for the
// lines of a LogQL query of the last since.
func queryEntries(t *testing.T, query, since string) ([]monEntry, error) {
	t.Helper()
	r := runMonitoring(t, 2*time.Minute, "local", "logs", query,
		"--output=jsonl", "--include-common-labels", "--since="+since, "--limit=5000")
	if r.code != 0 {
		return nil, fmt.Errorf("logs %s exited %d:\n%s", query, r.code, r.all())
	}
	var entries []monEntry
	for _, line := range strings.Split(r.stdout, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e monEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("a line of jsonl output is not JSON: %q: %w", line, err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// pollEntries repeats a query until done accepts its entries or the limit
// passes, and returns the last entries and whether they were accepted.
func pollEntries(t *testing.T, limit time.Duration, query, since string, done func([]monEntry) bool) ([]monEntry, bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		entries, err := queryEntries(t, query, since)
		if err != nil {
			t.Logf("querying Loki: %v", err)
		} else if done(entries) {
			return entries, true
		}
		if time.Now().After(deadline) {
			return entries, false
		}
		time.Sleep(2 * time.Second)
	}
}

func atLeast(n int) func([]monEntry) bool {
	return func(e []monEntry) bool { return len(e) >= n }
}

// newMarker is 32 lower-case hex characters.
func newMarker(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// markedCall sends a call to /api/version with the id as its trace id, and
// returns the status it was answered with.
func markedCall(id string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteURL+"/api/version", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Trace-Id", id)
	resp, err := newClient(nil).Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// mustMarkedCall sends one marked call and requires status 200.
func mustMarkedCall(t *testing.T) string {
	t.Helper()
	id := newMarker(t)
	status, err := markedCall(id)
	if err != nil || status != http.StatusOK {
		t.Fatalf("a call to /api/version: status %d, error %v", status, err)
	}
	return id
}

// monitoringTasks lists the ids of every task of a monitoring service, sorted.
func monitoringTasks(t *testing.T, service string) []string {
	t.Helper()
	tasks := serviceTasks(t, service)
	slices.Sort(tasks)
	return tasks
}

// monContainer is the one running container of a monitoring service.
func monContainer(t *testing.T, service string) string {
	t.Helper()
	out := strings.Fields(mustDocker(t, "ps", "-q", "--no-trunc", "--filter", "label=com.docker.swarm.service.name="+service))
	if len(out) != 1 {
		t.Fatalf("running containers of %s: %v, want one", service, out)
	}
	return out[0]
}

// monitoringSnapshot is what deploy/scripts/monitoring could change on the
// host.
func monitoringSnapshot(t *testing.T) string {
	t.Helper()
	parts := []string{
		mustDocker(t, "stack", "ls", "--format", "{{.Name}} {{.Services}}"),
		mustDocker(t, "config", "ls", "--format", "{{.Name}}"),
		mustDocker(t, "network", "ls", "--format", "{{.Name}}"),
		mustDocker(t, "volume", "ls", "--format", "{{.Name}}"),
		strings.Join(monitoringTasks(t, monLoki), ","),
		strings.Join(monitoringTasks(t, monAlloy), ","),
		strings.Join(monitoringTasks(t, monGrafana), ","),
	}
	return strings.Join(parts, "\n--\n")
}

// grafanaSignIn signs in to Grafana as the email through the fake identity
// provider, with a new cookie jar: Grafana's sign-in sends the browser to
// the provider, whose form is posted, and the provider sends it back. It
// returns a client holding the jar, whatever Grafana made of the sign-in.
func grafanaSignIn(ctx context.Context, email string) (*http.Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	first := newClient(jar)
	first.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, grafanaURL+"/login/generic_oauth", nil)
	if err != nil {
		return nil, err
	}
	resp, err := first.Do(req)
	if err != nil {
		return nil, fmt.Errorf("starting Grafana's sign-in: %w", err)
	}
	_ = resp.Body.Close()
	location := resp.Header.Get("Location")
	if resp.StatusCode < 300 || resp.StatusCode > 399 || location == "" {
		return nil, fmt.Errorf("Grafana's sign-in answered %d with no redirect", resp.StatusCode)
	}

	form := url.Values{"email": {email}, "decision": {"allow"}}
	req, err = http.NewRequestWithContext(ctx, http.MethodPost, location, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := newClient(jar)
	resp, err = client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("posting the provider's form: %w", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return client, nil
}

// grafanaGet asks Grafana for a path with the client, and returns the status
// and the body.
func grafanaGet(t *testing.T, client *http.Client, path string) (int, string) {
	t.Helper()
	return grafanaDo(t, client, http.MethodGet, path, "")
}
