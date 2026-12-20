//go:build staging && monitoring

package stagingcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Criterion 5.
func TestMonitoringLogsPrintsServiceAndQueryLines(t *testing.T) {
	monUp(t)
	id := mustMarkedCall(t)
	query := `{service="backend"} |= "` + id + `"`
	if _, ok := pollEntries(t, 30*time.Second, query, "15m", atLeast(1)); !ok {
		t.Fatal("the marked line did not reach Loki")
	}

	// A service's name.
	r := runMonitoring(t, time.Minute, "local", "logs", "backend", "--since=15m", "--limit=5000")
	if r.code != 0 {
		t.Fatalf("logs backend exited %d:\n%s", r.code, r.all())
	}
	if !strings.Contains(r.stdout, id) {
		t.Errorf("logs backend does not print the line of the marked call")
	}

	// A query, taken as written: every line is Caddy's.
	var caddy []monEntry
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		var err error
		caddy, err = queryEntries(t, `{service="caddy"}`, "15m")
		if err != nil {
			t.Fatal(err)
		}
		if len(caddy) > 0 || time.Now().After(deadline) {
			break
		}
	}
	if len(caddy) == 0 {
		t.Fatal("logs '{service=\"caddy\"}' printed no line")
	}
	for _, e := range caddy {
		if e.Labels["service"] != "caddy" {
			t.Fatalf("a line of the query {service=\"caddy\"} has labels %v", e.Labels)
		}
	}

	// With --output=jsonl each line is one JSON object.
	for _, arg := range []string{"backend", `{service="caddy"}`} {
		r := runMonitoring(t, time.Minute, "local", "logs", arg, "--since=15m", "--limit=50", "--output=jsonl")
		if r.code != 0 {
			t.Fatalf("logs %s --output=jsonl exited %d:\n%s", arg, r.code, r.all())
		}
		lines := 0
		for _, line := range strings.Split(strings.TrimRight(r.stdout, "\n"), "\n") {
			var object map[string]any
			if err := json.Unmarshal([]byte(line), &object); err != nil {
				t.Errorf("logs %s --output=jsonl printed a line that is not a JSON object: %q", arg, line)
			}
			lines++
		}
		if lines == 0 {
			t.Errorf("logs %s --output=jsonl printed nothing", arg)
		}
	}
}

// Criterion 6.
func TestMonitoringLogsWhenNotRunning(t *testing.T) {
	monDown(t)
	for _, arg := range []string{"backend", `{service="caddy"}`} {
		r := runMonitoring(t, time.Minute, "local", "logs", arg)
		if r.code == 0 {
			t.Errorf("logs %s exited 0 with monitoring stopped", arg)
		}
		if !strings.Contains(strings.ToLower(r.all()), "not running") {
			t.Errorf("logs %s does not say that monitoring is not running:\n%s", arg, r.all())
		}
	}
}

// Criterion 8.
func TestMonitoringLogsThroughTheDeployer(t *testing.T) {
	monUp(t)
	id := mustMarkedCall(t)
	if _, ok := pollEntries(t, 30*time.Second, `{service="backend"} |= "`+id+`"`, "15m", atLeast(1)); !ok {
		t.Fatal("the marked line did not reach Loki")
	}
	// Standard output alone, since logcli's notices go to standard error: the
	// newest of five lines is the marked call's, so its id must be printed.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker",
		deployerArgs(t, []string{"--rm"}, nil, "monitoring", "local", "logs", "backend", "--limit=5")...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		t.Fatalf("the deployer's monitoring logs: %v\n%s\n%s", err, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), id) {
		t.Errorf("the deployer's logs backend --limit=5 does not print the marked call's line:\n%s", stdout.String())
	}
	// Flags reach logcli unchanged: with jsonl each line is an object of the backends.
	out, err := runDeployer(t, 3*time.Minute, nil, "monitoring", "local", "logs", "backend",
		"--limit=5", "--output=jsonl", "--include-common-labels")
	if err != nil {
		t.Fatalf("the deployer's monitoring logs with flags: %v\n%s", err, out)
	}
	lines := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		// runDeployer returns standard error too, where logcli prints its
		// notices; the lines themselves are the objects.
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var e monEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Errorf("a line the deployer printed is not JSON: %q", line)
			continue
		}
		lines++
		if e.Labels["service"] != "backend" {
			t.Errorf("a line the deployer printed has labels %v, want service backend", e.Labels)
		}
	}
	if lines == 0 {
		t.Error("the deployer printed no backend line with --output=jsonl")
	}
}

var seriesPair = regexp.MustCompile(`(\w+)="([^"]*)"`)

// seriesOf lists the label sets of every stream of the last day.
func seriesOf(t *testing.T) []map[string]string {
	t.Helper()
	out, err := logcli(t, "series", "--since=24h", "{}")
	if err != nil {
		t.Logf("series with the empty selector: %v", err)
		out, err = logcli(t, "series", "--since=24h", `{service=~".+"}`)
		if err != nil {
			t.Fatal(err)
		}
	}
	var all []map[string]string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		set := map[string]string{}
		for _, m := range seriesPair.FindAllStringSubmatch(line, -1) {
			set[m[1]] = m[2]
		}
		all = append(all, set)
	}
	return all
}

// Criterion 10.
func TestMonitoringBackendLineArrivesOnceWithItsTask(t *testing.T) {
	monUp(t)
	id := mustMarkedCall(t)
	query := `{service="backend"} |= "` + id + `"`
	if _, ok := pollEntries(t, 30*time.Second, query, "15m", atLeast(1)); !ok {
		t.Fatal("the marked line is not in Loki within 30 seconds")
	}
	// Wait a little, so that a doubled line has arrived too.
	time.Sleep(5 * time.Second)
	entries, err := queryEntries(t, query, "15m")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the marked line is in Loki %d times, want once", len(entries))
	}
	if got := entries[0].Labels; got["stack"] != "nommie-local" || got["service"] != "backend" {
		t.Errorf("the line's labels are %v, want stack nommie-local and service backend", got)
	}

	// The task: exactly one of the backends' running tasks returns the line.
	names := strings.Fields(mustDocker(t, "ps", "--filter", "label=com.docker.swarm.service.name="+backendService,
		"--format", `{{.Label "com.docker.swarm.task.name"}}`))
	if len(names) == 0 {
		t.Fatal("no running backend task")
	}
	matching := 0
	for _, name := range names {
		found, err := queryEntries(t, `{service="backend"} | task="`+name+`" |= "`+id+`"`, "15m")
		if err != nil {
			t.Fatal(err)
		}
		if len(found) > 0 {
			matching++
		}
	}
	if matching != 1 {
		t.Errorf("the line is returned for %d of the backends' task names %v, want exactly 1", matching, names)
	}

	// task is structured metadata, not a label.
	for _, set := range seriesOf(t) {
		if _, ok := set["task"]; ok {
			t.Errorf("a stream has a label task: %v", set)
		}
	}
	labels, err := logcli(t, "labels", "--since=24h")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(strings.Fields(labels), "task") {
		t.Errorf("Loki lists task among its labels:\n%s", labels)
	}
}

// Criterion 11.
func TestMonitoringEveryServiceHasLines(t *testing.T) {
	monUp(t)
	mustMarkedCall(t)
	stacks := map[string]string{
		"postgres": "nommie-local", "backend": "nommie-local", "caddy": "nommie-local", "fakeidp": "nommie-local",
		"grafana": "nommie-local-monitoring",
	}
	for service, stack := range stacks {
		entries, ok := pollEntries(t, 60*time.Second, `{service="`+service+`"}`, "24h", atLeast(1))
		if !ok {
			t.Errorf("no line of service %s in Loki after up", service)
			continue
		}
		if entries[0].Labels["stack"] != stack {
			t.Errorf("a line of %s has stack %q, want %s", service, entries[0].Labels["stack"], stack)
		}
	}
}

// startHeld starts a detached container of a stock image that logs the
// marker and sleeps, and removes it when the test ends.
func startHeld(t *testing.T, name, marker string, extra ...string) {
	t.Helper()
	_, _ = docker(30*time.Second, "rm", "-f", name)
	args := []string{"run", "-d", "--name", name}
	args = append(args, extra...)
	args = append(args, "--entrypoint", "bash", alloyImage(t), "-c", "echo "+marker+"; sleep 600")
	mustDocker(t, args...)
	t.Cleanup(func() { _, _ = docker(30*time.Second, "rm", "-f", name) })
}

// Criterion 12.
func TestMonitoringOnlyTheEnvironmentsStacksArrive(t *testing.T) {
	monUp(t)
	allowed := []string{"nommie-local", "nommie-local-migrate", "nommie-local-publish", "nommie-local-monitoring"}
	series := seriesOf(t)
	if len(series) == 0 {
		t.Fatal("Loki lists no stream")
	}
	for _, set := range series {
		if !slices.Contains(allowed, set["stack"]) {
			t.Errorf("a stream has stack %q, want one of %v: %v", set["stack"], allowed, set)
		}
		if set["service"] == "" {
			t.Errorf("a stream has no service label: %v", set)
		}
	}

	// Containers outside those stacks: one with no stack, one of a stack whose
	// name only begins as the environment's does.
	plain, other := newMarker(t), newMarker(t)
	startHeld(t, "monitoring-test-outside-"+plain[:8], plain)
	startHeld(t, "monitoring-test-other-stack-"+other[:8], other,
		"--label", "com.docker.stack.namespace=nommie-local-other")
	time.Sleep(30 * time.Second)
	for _, marker := range []string{plain, other} {
		for _, selector := range []string{`{stack=~".+"}`, `{service=~".+"}`} {
			entries, err := queryEntries(t, selector+` |= "`+marker+`"`, "15m")
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Errorf("a line of a container outside the environment's stacks is in Loki (%s, %v)", selector, entries[0].Labels)
			}
		}
	}
}

// Criterion 13.
func TestMonitoringAutomaticDeployContainer(t *testing.T) {
	monUp(t)
	marker := newMarker(t)
	startHeld(t, "nommie-local-automatic-deploy", marker)
	query := `{service="automatic-deploy"} |= "` + marker + `"`
	if _, ok := pollEntries(t, 30*time.Second, query, "15m", atLeast(1)); !ok {
		t.Fatal("the container's marker is not in Loki within 30 seconds")
	}
	time.Sleep(10 * time.Second)
	entries, err := queryEntries(t, query, "15m")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the marker is in Loki %d times, want once", len(entries))
	}
	if got := entries[0].Labels; got["stack"] != "nommie-local" || got["service"] != "automatic-deploy" {
		t.Errorf("the line's labels are %v, want stack nommie-local and service automatic-deploy", got)
	}
}

// Criterion 14.
func TestMonitoringLinesSurviveABackendReplacement(t *testing.T) {
	ensureTwoBackendsAtEnd(t)
	monUp(t)
	c := startCalls(t)
	time.Sleep(3 * time.Second)
	if out, err := docker(5*time.Minute, "service", "update", "--force", backendService); err != nil {
		t.Fatalf("replacing the backends: %v\n%s", err, out)
	}
	time.Sleep(3 * time.Second)
	calls := c.stop()
	requireEveryAnsweredCallOnce(t, c, calls, 30*time.Second)
}

// Criterion 15.
func TestMonitoringLinesSurviveAnAlloyRestart(t *testing.T) {
	monUp(t)
	c := startCalls(t)
	time.Sleep(3 * time.Second)
	if out, err := docker(5*time.Minute, "service", "update", "--force", monAlloy); err != nil {
		t.Fatalf("restarting Alloy: %v\n%s", err, out)
	}
	if got := replicas(t, monAlloy); got != "1/1" {
		t.Fatalf("Alloy replicas = %s after its update, want 1/1", got)
	}
	time.Sleep(3 * time.Second)
	calls := c.stop()
	requireEveryAnsweredCallOnce(t, c, calls, 60*time.Second)
}
