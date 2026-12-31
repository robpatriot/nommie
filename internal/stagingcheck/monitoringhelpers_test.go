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
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/stack"
)

const (
	// monProject is local staging's monitoring, a Compose project.
	monProject = "nommie-local-monitoring"

	// The services of the project.
	monLoki       = "loki"
	monAlloy      = "alloy"
	monPrometheus = "prometheus"
	monGrafana    = "grafana"

	// The labels by which Compose marks a container with its project and its
	// service.
	composeProjectLabel = "com.docker.compose.project"
	composeServiceLabel = "com.docker.compose.service"

	grafanaURL = "http://localhost:3000"
)

var monServices = []string{monLoki, monAlloy, monPrometheus, monGrafana}

var monVolumes = []string{
	monProject + "_loki-data", monProject + "_alloy-data",
	monProject + "_prometheus-data", monProject + "_grafana-data",
}

// monProgram is the deployer's program, which TestMain compiles.
var monProgram string

// TestMain compiles the deployer's program once: `go tool` cannot serve a test
// that changes a copy of deploy/, which is outside the module. It leaves local
// staging as it found it: monitoring stopped and its volumes removed, so that a
// later run starts from nothing.
func TestMain(m *testing.M) { os.Exit(runMonitoringTests(m)) }

func runMonitoringTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "nommie-deployer-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	monProgram = filepath.Join(dir, "deployer")
	if out, err := exec.Command("go", "build", "-o", monProgram, "../../cmd/deployer").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "compiling the deployer: %v\n%s", err, out)
		return 1
	}
	code := m.Run()
	cmd := exec.Command(monProgram, "monitoring", "local", "down")
	cmd.WaitDelay = 5 * time.Second
	_, _ = cmd.CombinedOutput()
	_, _ = docker(time.Minute, append([]string{"volume", "rm"}, monVolumes...)...)
	return code
}

type monResult struct {
	stdout, stderr string
	code           int
}

func (r monResult) all() string { return r.stdout + r.stderr }

// runMonitoring runs the deployer's monitoring with the arguments, within the
// limit. code is -1 when the command could not run or was cut off.
func runMonitoring(t *testing.T, limit time.Duration, args ...string) monResult {
	t.Helper()
	return runMonitoringIn(t, filepath.Join(repoRoot(t), "deploy"), limit, args...)
}

// runMonitoringIn is runMonitoring with the files in the given folder, which is a copy of deploy/ when a test changes a file.
func runMonitoringIn(t *testing.T, folder string, limit time.Duration, args ...string) monResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, monProgram, append([]string{"monitoring"}, args...)...)
	cmd.Dir = folder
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
	r := runMonitoring(t, 5*time.Minute, "local", "up")
	if r.code != 0 {
		t.Fatalf("monitoring local up exited %d:\n%s", r.code, r.all())
	}
}

func monDown(t *testing.T) {
	t.Helper()
	r := runMonitoring(t, 3*time.Minute, "local", "down")
	if r.code != 0 {
		t.Fatalf("monitoring local down exited %d:\n%s", r.code, r.all())
	}
}

// copiedDeploy is a copy of deploy/, whose files a test may change.
func copiedDeploy(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "deploy")
	copyDir(t, filepath.Join(repoRoot(t), "deploy"), dir)
	return dir
}

// appendToFile adds text at the end of a file of a copy of deploy/.
func appendToFile(t *testing.T, path, text string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, text...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// listedImage is the image deploy/Dockerfile.upstream gives a name.
func listedImage(t *testing.T, name string) string {
	t.Helper()
	list, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy", "Dockerfile.upstream"))
	if err != nil {
		t.Fatal(err)
	}
	image, found := stack.Upstream(string(list), name)
	if !found {
		t.Fatalf("deploy/Dockerfile.upstream names no image %s", name)
	}
	return image
}

// composeContainers lists the full ids of a project's containers, or of one
// service's, running ones alone unless all is set, sorted.
func composeContainers(t *testing.T, project, service string, all bool) []string {
	t.Helper()
	args := []string{"ps", "--quiet", "--no-trunc", "--filter", "label=" + composeProjectLabel + "=" + project}
	if service != "" {
		args = append(args, "--filter", "label="+composeServiceLabel+"="+service)
	}
	if all {
		args = append(args, "--all")
	}
	ids := strings.Fields(mustDocker(t, args...))
	slices.Sort(ids)
	return ids
}

// monContainer is the one running container of a service of local staging's
// monitoring.
func monContainer(t *testing.T, service string) string {
	t.Helper()
	ids := composeContainers(t, monProject, service, false)
	if len(ids) != 1 {
		t.Fatalf("running containers of %s in %s: %v, want one", service, monProject, ids)
	}
	return ids[0]
}

// monIDs is the id of the container of each service of local staging's
// monitoring.
func monIDs(t *testing.T) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, service := range monServices {
		ids[service] = monContainer(t, service)
	}
	return ids
}

// wgetFrom asks a URL from the network namespace of a container, with a
// throwaway container of Grafana's image, which has wget.
func wgetFrom(t *testing.T, id, url string) (string, error) {
	t.Helper()
	return docker(time.Minute, "run", "--rm", "--quiet", "--network", "container:"+id,
		"--entrypoint", "wget", listedImage(t, "grafana"), "-q", "-O", "-", url)
}

// monEntry is a line of `logs --output=jsonl --include-common-labels`.
type monEntry struct {
	Labels map[string]string `json:"labels"`
}

// queryEntries asks Loki, through the deployer's monitoring logs, for the
// lines of a LogQL query of the last since.
func queryEntries(t *testing.T, query, since string) ([]monEntry, error) {
	t.Helper()
	r := runMonitoring(t, 2*time.Minute, "local", "logs", query,
		"--output=jsonl", "--include-common-labels", "--since="+since, "--limit=5000")
	if r.code != 0 {
		return nil, fmt.Errorf("logs %s exited %d:\n%s", query, r.code, r.all())
	}
	var entries []monEntry
	for line := range strings.Lines(r.stdout) {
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

// grafanaDo sends a request to Grafana, with no cookie and no credentials, and
// returns the status and the body. A body is sent as JSON.
func grafanaDo(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, grafanaURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := newClient(nil).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: reading the body: %v", method, path, err)
	}
	return resp.StatusCode, string(b)
}

// copyDir copies the files of src into dst with their modes.
func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		// Files of values are never copied, so that a real one is not.
		if strings.HasSuffix(d.Name(), ".env") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatalf("copying %s: %v", src, err)
	}
}
