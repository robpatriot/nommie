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

	// A query, taken as written: every line is Caddy's.
	if _, ok := pollEntries(t, 30*time.Second, `{service="caddy"}`, "15m", atLeast(1)); !ok {
		t.Fatal("no line of Caddy reached Loki")
	}
	stdout.Reset()
	stderr.Reset()
	queryCtx, cancelQuery := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancelQuery()
	cmd = exec.CommandContext(queryCtx, "docker",
		deployerArgs(t, []string{"--rm"}, nil, "monitoring", "local", "logs", `{service="caddy"}`,
			"--since=15m", "--limit=50", "--output=jsonl", "--include-common-labels")...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		t.Fatalf("the deployer's monitoring logs with a query: %v\n%s\n%s", err, stdout.String(), stderr.String())
	}
	caddy := strings.TrimRight(stdout.String(), "\n")
	if caddy == "" {
		t.Fatal(`the deployer printed no line for the query {service="caddy"}`)
	}
	for _, line := range strings.Split(caddy, "\n") {
		var e monEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Errorf("a line the deployer printed for the query is not a JSON object: %q", line)
			continue
		}
		if e.Labels["service"] != "caddy" {
			t.Errorf("a line of the query {service=\"caddy\"} has labels %v", e.Labels)
		}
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

// Criterion 11.
func TestMonitoringEveryServiceHasLines(t *testing.T) {
	monUp(t)
	id := mustMarkedCall(t)
	query := `{service="backend"} |= "` + id + `"`
	entries, ok := pollEntries(t, 30*time.Second, query, "15m", atLeast(1))
	if !ok {
		t.Fatal("the marked line is not in Loki within 30 seconds")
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

	// Loki logs warnings and errors alone, so it may have written no line: its
	// own container is asked before Loki is.
	stacks := map[string]string{
		"postgres": "nommie-local", "backend": "nommie-local", "caddy": "nommie-local", "fakeidp": "nommie-local",
		monAlloy: monProject, monPrometheus: monProject, monGrafana: monProject,
	}
	if strings.TrimSpace(mustDocker(t, "logs", monContainer(t, monLoki))) != "" {
		stacks[monLoki] = monProject
	}
	for service, stack := range stacks {
		entries, ok := pollEntries(t, 60*time.Second, `{service="`+service+`"}`, "24h", atLeast(1))
		if !ok {
			t.Errorf("no line of service %s in Loki after up", service)
			continue
		}
		for _, e := range entries {
			if e.Labels["stack"] != stack {
				t.Errorf("a line of %s has stack %q, want %s", service, e.Labels["stack"], stack)
				break
			}
			if task, has := e.Labels["task"]; has && stack == monProject {
				t.Errorf("a line of %s has the task %q, want none", service, task)
				break
			}
		}
	}
}

// printingContainer runs a container that writes the marker once a second
// until the test ends, and is on no network.
func printingContainer(t *testing.T, name, marker string, labels ...string) {
	t.Helper()
	args := []string{"run", "--detach", "--quiet", "--name", name, "--network", "none"}
	for _, label := range labels {
		args = append(args, "--label", label)
	}
	args = append(args, "--entrypoint", "sh", listedImage(t, "grafana"),
		"-c", "while true; do echo "+marker+"; sleep 1; done")
	t.Cleanup(func() { _, _ = docker(30*time.Second, "rm", "--force", "--volumes", name) })
	mustDocker(t, args...)
}

// requireArrives waits for the marker's lines and checks their labels. An
// empty task means the lines have none.
func requireArrives(t *testing.T, marker, stack, service, task string) {
	t.Helper()
	entries, ok := pollEntries(t, 60*time.Second, `{stack=~".+"} |= "`+marker+`"`, "15m", atLeast(1))
	if !ok {
		t.Errorf("no line of the container of %s, %s, is in Loki within 60s", stack, service)
		return
	}
	got := entries[0].Labels
	if got["stack"] != stack || got["service"] != service || got["task"] != task {
		t.Errorf("a line has the labels %v, want stack %s, service %s and task %q", got, stack, service, task)
	}
}

// The containers that stand for a job's task and for the automatic deploy, and
// the one that stands for Loki, carry what Swarm, the deploy and Compose mark
// theirs with: a job runs too briefly to be read, and Loki may write nothing.
func TestMonitoringLabelsTheLinesOfEachKindOfContainer(t *testing.T) {
	monUp(t)
	// Taken before the stand-in for Loki, which shares its labels.
	loki := monContainer(t, monLoki)

	job, deploy, own := newMarker(t), newMarker(t), newMarker(t)
	task := "nommie-local-migrate_migrate.1." + job
	printingContainer(t, "nommie-test-job", job,
		"com.docker.stack.namespace=nommie-local-migrate",
		"com.docker.swarm.service.name=nommie-local-migrate_migrate",
		"com.docker.swarm.task.name="+task)
	printingContainer(t, "nommie-local-automatic-deploy", deploy)
	requireArrives(t, job, "nommie-local-migrate", "migrate", task)
	requireArrives(t, deploy, "nommie-local", "automatic-deploy", "")

	printingContainer(t, "nommie-test-own-loki", own,
		composeProjectLabel+"="+monProject, composeServiceLabel+"="+monLoki)
	var entries []monEntry
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(2 * time.Second) {
		out, err := logcliOn(t, loki, "query", `{stack=~".+"} |= "`+own+`"`,
			"--since=15m", "--output=jsonl", "--include-common-labels")
		if err != nil {
			t.Fatal(err)
		}
		if entries, err = parseEntries(out); err != nil {
			t.Fatal(err)
		}
		if len(entries) > 0 || time.Now().After(deadline) {
			break
		}
	}
	if len(entries) == 0 {
		t.Fatal("no line of a container of the project's service loki is in Loki within 60s")
	}
	got := entries[0].Labels
	if _, has := got["task"]; has || got["stack"] != monProject || got["service"] != monLoki {
		t.Errorf("a line has the labels %v, want stack %s, service loki and no task", got, monProject)
	}
}

func TestMonitoringNoLineFromOutsideTheEnvironmentArrives(t *testing.T) {
	monUp(t)
	// The monitoring of another environment on the same host.
	const other = "monother"
	ownEnvironment(t, other)
	if r := runMonitoring(t, 5*time.Minute, other, "up"); r.code != 0 {
		t.Fatalf("%s up exited %d:\n%s", other, r.code, r.all())
	}
	// This up was on empty volumes, so what a first one leaves is read here,
	// on the port of an environment with none of its own.
	collected := time.Now().Add(90 * time.Second)
	requireMonitoringDashboard(t, onPort("3003"))
	defer requireFourJobsUp(t, collected, onPort("3003"))
	// The control: it writes lines.
	if strings.TrimSpace(mustDocker(t, "logs", containerOf(t, projectOf(other), monGrafana))) == "" {
		t.Fatalf("Grafana of %s has written no line", other)
	}

	outside := map[string]string{}
	start := func(what, name string, labels ...string) {
		t.Helper()
		marker := newMarker(t)
		outside[what] = marker
		printingContainer(t, name, marker, labels...)
	}
	start("a container with no label", "nommie-test-plain")
	start("another environment's automatic deploy", "nommie-monother-automatic-deploy")
	start("another stack", "nommie-test-other-stack",
		"com.docker.stack.namespace=nommie-local-other",
		"com.docker.swarm.service.name=nommie-local-other_backend")
	start("another environment's monitoring", "nommie-test-other-project",
		composeProjectLabel+"="+projectOf(other), composeServiceLabel+"=test")
	start("a project that is not monitoring", "nommie-test-plain-project",
		composeProjectLabel+"=nommie-local", composeServiceLabel+"=test")

	// Started after all of them: once its line is in Loki, Alloy has looked
	// for containers since they began.
	control := newMarker(t)
	printingContainer(t, "nommie-local-automatic-deploy", control)
	requireArrives(t, control, "nommie-local", "automatic-deploy", "")
	// Longer than two of Alloy's looks, five seconds apart.
	time.Sleep(12 * time.Second)

	for what, marker := range outside {
		entries, err := queryEntries(t, `{stack=~".+"} |= "`+marker+`"`, "15m")
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("a line of %s is in Loki, with the labels %v", what, entries[0].Labels)
		}
	}
	for _, set := range seriesOf(t) {
		if set["stack"] == projectOf(other) {
			t.Errorf("local staging's Loki has a stream of %s: %v", other, set)
		}
	}
}

func TestMonitoringOnlyTheEnvironmentsStacksArrive(t *testing.T) {
	monUp(t)
	allowed := []string{"nommie-local", "nommie-local-migrate", "nommie-local-publish", monProject}

	// Run alone from nothing, the first lines may still be on their way.
	var series []map[string]string
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		series = seriesOf(t)
		if len(series) > 0 || time.Now().After(deadline) {
			break
		}
	}
	if len(series) == 0 {
		t.Fatal("Loki lists no stream within 30 seconds")
	}
	for _, set := range series {
		if !slices.Contains(allowed, set["stack"]) {
			t.Errorf("a stream has stack %q, want one of %v: %v", set["stack"], allowed, set)
		}
		if set["service"] == "" {
			t.Errorf("a stream has no service label: %v", set)
		}
	}
}
