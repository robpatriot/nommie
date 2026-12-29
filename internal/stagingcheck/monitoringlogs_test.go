//go:build staging && monitoring

package stagingcheck

import (
	"strings"
	"testing"
	"time"
)

func TestMonitoringEveryServiceHasLines(t *testing.T) {
	monUp(t)
	stacks := map[string]string{
		"postgres": "nommie-local", "backend": "nommie-local", "caddy": "nommie-local", "fakeidp": "nommie-local",
		monAlloy: monProject, monPrometheus: monProject, monGrafana: monProject,
	}
	// Loki logs warnings and errors alone, so it may have written no line: its
	// own container is asked before Loki is.
	if strings.TrimSpace(mustDocker(t, "logs", monContainer(t, monLoki))) != "" {
		stacks[monLoki] = monProject
	}
	for service, stack := range stacks {
		entries, ok := pollEntries(t, 60*time.Second, `{service="`+service+`"}`, "24h", atLeast(1))
		if !ok {
			t.Errorf("no line of service %s in Loki after up", service)
			continue
		}
		if got := entries[0].Labels["stack"]; got != stack {
			t.Errorf("a line of %s has stack %q, want %s", service, got, stack)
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

// Containers that carry the names and labels of what may share the host stand
// for it: nothing they write may reach this environment's Loki.
func TestMonitoringNoLineFromOutsideTheEnvironmentArrives(t *testing.T) {
	monUp(t)
	const other = "nommie-monother-monitoring"
	outside := map[string]string{}
	start := func(what, name string, labels ...string) {
		t.Helper()
		outside[what] = newMarker(t)
		printingContainer(t, name, outside[what], labels...)
	}
	start("a container with no label", "nommie-test-plain")
	start("another environment's automatic deploy", "nommie-monother-automatic-deploy")
	start("another stack", "nommie-test-other-stack",
		"com.docker.stack.namespace=nommie-local-other",
		"com.docker.swarm.service.name=nommie-local-other_backend")
	start("another environment's monitoring", "nommie-test-other-project",
		composeProjectLabel+"="+other, composeServiceLabel+"=test")
	start("a project that is not monitoring", "nommie-test-plain-project",
		composeProjectLabel+"=nommie-local", composeServiceLabel+"=test")

	// The control, started after all of them: once its line is in Loki, Alloy
	// has looked for containers since they began.
	control := newMarker(t)
	printingContainer(t, "nommie-local-automatic-deploy", control)
	entries, ok := pollEntries(t, 60*time.Second, `{stack=~".+"} |= "`+control+`"`, "15m", atLeast(1))
	if !ok {
		t.Fatal("no line of the environment's own automatic deploy is in Loki within 60s")
	}
	if got := entries[0].Labels; got["stack"] != "nommie-local" || got["service"] != "automatic-deploy" {
		t.Errorf("a line of the automatic deploy has the labels %v", got)
	}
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
	// Whatever else runs on the host: no stream of another stack, or of none.
	own := strings.Join([]string{"nommie-local", "nommie-local-migrate", "nommie-local-publish", monProject}, "|")
	for _, query := range []string{`{stack=~".+", stack!~"` + own + `"}`, `{service=~".+", stack=""}`} {
		entries, err := queryEntries(t, query, "24h")
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("%s finds a line with the labels %v", query, entries[0].Labels)
		}
	}
}
