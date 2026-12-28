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
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	// monProject is local staging's monitoring, a Compose project.
	monProject        = "nommie-local-monitoring"
	monDefaultNetwork = monProject + "_default"
	monLokiNetwork    = monProject + "_loki"
	monGrafanaNetwork = monProject + "_grafana"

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

// TestMain leaves local staging as it found it: monitoring stopped and its
// volumes removed, so that a later run starts from nothing.
func TestMain(m *testing.M) {
	code := m.Run()
	root, err := filepath.Abs("../..")
	if err == nil {
		cmd := exec.Command(filepath.Join(root, "deploy", "scripts", "monitoring"), "local", "down")
		cmd.WaitDelay = 5 * time.Second
		_, _ = cmd.CombinedOutput()
	}
	_, _ = docker(time.Minute, append([]string{"volume", "rm"}, monVolumes...)...)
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
	return runMonitoringIn(t, filepath.Join(repoRoot(t), "deploy"), limit, args...)
}

// runMonitoringIn is runMonitoring for the command and files in the given
// folder, which is a copy of deploy/ when a test changes a file.
func runMonitoringIn(t *testing.T, folder string, limit time.Duration, args ...string) monResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(folder, "scripts", "monitoring"), args...)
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
	r := runMonitoring(t, 5*time.Minute, "local", "up")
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

func projectOf(environment string) string { return "nommie-" + environment + "-monitoring" }

// ownEnvironment claims the monitoring of an environment other than local for
// one test, and removes it, volumes and all, when the test ends. An
// environment the host already holds something of is left alone, and the test
// skipped.
func ownEnvironment(t *testing.T, environment string) {
	t.Helper()
	project := projectOf(environment)
	containers := composeContainers(t, project, "", true)
	volumes := strings.Fields(mustDocker(t, "volume", "ls", "--quiet", "--filter", "label="+composeProjectLabel+"="+project))
	if len(containers) != 0 || len(volumes) != 0 {
		t.Skipf("the host already holds %s (containers %v, volumes %v), which the test would remove", project, containers, volumes)
	}
	t.Cleanup(func() {
		r := runMonitoring(t, 3*time.Minute, environment, "down")
		if r.code != 0 {
			t.Errorf("%s down exited %d:\n%s", environment, r.code, r.all())
		}
		for _, volume := range []string{
			project + "_loki-data", project + "_alloy-data",
			project + "_prometheus-data", project + "_grafana-data",
		} {
			if out, err := docker(time.Minute, "volume", "rm", "--force", volume); err != nil {
				t.Errorf("removing %s: %v\n%s", volume, err, out)
			}
		}
	})
}

// listedImage is the image deploy/Dockerfile.upstream gives a name, as
// deploy/scripts/upstream prints it.
func listedImage(t *testing.T, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(repoRoot(t), "deploy", "scripts", "upstream"), name)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("deploy/scripts/upstream %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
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
	return containerOf(t, monProject, service)
}

func containerOf(t *testing.T, project, service string) string {
	t.Helper()
	ids := composeContainers(t, project, service, false)
	if len(ids) != 1 {
		t.Fatalf("running containers of %s in %s: %v, want one", service, project, ids)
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

// inspectFormat is one field of `docker inspect` of a container.
func inspectFormat(t *testing.T, id, format string) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "inspect", "--format", format, id))
}

// wgetFrom asks a URL from the network namespace of a container, with a
// throwaway container of Grafana's image, which has wget.
func wgetFrom(t *testing.T, id, url string) (string, error) {
	t.Helper()
	return docker(time.Minute, "run", "--rm", "--quiet", "--network", "container:"+id,
		"--entrypoint", "wget", listedImage(t, "grafana"), "-q", "-O", "-", url)
}

// logcli runs logcli itself, in a container in the network namespace of local
// staging's Loki, and returns its standard output.
func logcli(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return logcliOn(t, monContainer(t, monLoki), args...)
}

// logcliOn is logcli for the Loki of the container with the id.
func logcliOn(t *testing.T, id string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	full := []string{"run", "--rm", "--quiet", "--network", "container:" + id,
		listedImage(t, "logcli"), "--addr=http://127.0.0.1:3100", "-q"}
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

func parseEntries(out string) ([]monEntry, error) {
	var entries []monEntry
	for _, line := range strings.Split(out, "\n") {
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

// queryEntries asks Loki, through deploy/scripts/monitoring logs, for the
// lines of a LogQL query of the last since.
func queryEntries(t *testing.T, query, since string) ([]monEntry, error) {
	t.Helper()
	r := runMonitoring(t, 2*time.Minute, "local", "logs", query,
		"--output=jsonl", "--include-common-labels", "--since="+since, "--limit=5000")
	if r.code != 0 {
		return nil, fmt.Errorf("logs %s exited %d:\n%s", query, r.code, r.all())
	}
	return parseEntries(r.stdout)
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

// swarmSnapshot is what there is of Swarm's: stacks, services with the
// version of each definition, secrets, configs and networks.
func swarmSnapshot(t *testing.T) string {
	t.Helper()
	services := strings.Fields(mustDocker(t, "service", "ls", "--quiet"))
	slices.Sort(services)
	versions := ""
	if len(services) > 0 {
		versions = mustDocker(t, append([]string{"service", "inspect", "--format",
			"{{.ID}} {{.Spec.Name}} {{.Version.Index}}"}, services...)...)
	}
	sorted := func(out string) string {
		lines := strings.Split(strings.TrimSpace(out), "\n")
		slices.Sort(lines)
		return strings.Join(lines, "\n")
	}
	return strings.Join([]string{
		sorted(mustDocker(t, "stack", "ls", "--format", "{{.Name}} {{.Services}}")),
		sorted(versions),
		sorted(mustDocker(t, "secret", "ls", "--format", "{{.ID}} {{.Name}}")),
		sorted(mustDocker(t, "config", "ls", "--format", "{{.ID}} {{.Name}}")),
		sorted(mustDocker(t, "network", "ls", "--filter", "scope=swarm", "--format", "{{.ID}} {{.Name}}")),
	}, "\n--\n")
}

// monitoringSnapshot is what deploy/scripts/monitoring could change on the
// host.
func monitoringSnapshot(t *testing.T) string {
	t.Helper()
	return strings.Join([]string{
		swarmSnapshot(t),
		mustDocker(t, "network", "ls", "--format", "{{.Name}}"),
		mustDocker(t, "volume", "ls", "--format", "{{.Name}}"),
		strings.Join(composeContainers(t, monProject, "", true), ","),
		strings.Join(composeContainers(t, monProject, "", false), ","),
	}, "\n--\n")
}

// grafanaDo sends a request to Grafana with the client and returns the status
// and the body. A body is sent as JSON.
func grafanaDo(t *testing.T, client *http.Client, method, path, body string, mods ...func(*http.Request)) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, grafanaURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, mod := range mods {
		mod(req)
	}
	resp, err := client.Do(req)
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

// grafanaGet asks Grafana for a path with the client, and returns the status
// and the body.
func grafanaGet(t *testing.T, client *http.Client, path string) (int, string) {
	t.Helper()
	return grafanaDo(t, client, http.MethodGet, path, "")
}

// requireGrafanaHealthy fails unless /api/health answers 200 with the database
// ok.
func requireGrafanaHealthy(t *testing.T) {
	t.Helper()
	status, body := grafanaGet(t, newClient(nil), "/api/health")
	if status != http.StatusOK {
		t.Fatalf("GET /api/health answered %d, want 200:\n%s", status, body)
	}
	var health struct {
		Database string `json:"database"`
	}
	if err := json.Unmarshal([]byte(body), &health); err != nil {
		t.Fatalf("decoding /api/health: %v\n%s", err, body)
	}
	if health.Database != "ok" {
		t.Errorf("Grafana's database is %q, want ok:\n%s", health.Database, body)
	}
}
