//go:build staging && monitoring

package stagingcheck

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func stackListed(t *testing.T, stack string) bool {
	t.Helper()
	return slices.Contains(strings.Fields(mustDocker(t, "stack", "ls", "--format", "{{.Name}}")), stack)
}

func networkExists(name string) bool {
	_, err := docker(30*time.Second, "network", "inspect", name)
	return err == nil
}

func volumeExists(name string) bool {
	_, err := docker(30*time.Second, "volume", "inspect", name)
	return err == nil
}

// Criterion 1.
func TestMonitoringUpDeploysTheStack(t *testing.T) {
	monDown(t)
	monUp(t)
	if !stackListed(t, monStack) {
		t.Errorf("the stack %s is not deployed", monStack)
	}
	for _, service := range []string{monLoki, monAlloy, monGrafana} {
		if got := replicas(t, service); got != "1/1" {
			t.Errorf("%s replicas = %s, want 1/1", service, got)
		}
		running := strings.Fields(mustDocker(t, "service", "ps", "-q", "--no-trunc", "--filter", "desired-state=running", service))
		if len(running) != 1 {
			t.Errorf("%s has %d tasks wanted running, want 1", service, len(running))
		}
		state := mustDocker(t, "service", "ps", "--filter", "desired-state=running", "--format", "{{.CurrentState}}", service)
		if !strings.HasPrefix(strings.TrimSpace(state), "Running") {
			t.Errorf("the task of %s is %q, want Running", service, strings.TrimSpace(state))
		}
	}
	// Up returns only once Loki answers: a query is answered at once.
	if _, err := logcli(t, "labels", "--since=1m"); err != nil {
		t.Errorf("Loki does not answer right after up: %v", err)
	}
}

// Criterion 2.
func TestMonitoringUpTwiceReplacesNothing(t *testing.T) {
	monUp(t)
	lokiBefore, alloyBefore := monitoringTasks(t, monLoki), monitoringTasks(t, monAlloy)
	monUp(t)
	if after := monitoringTasks(t, monLoki); !slices.Equal(lokiBefore, after) {
		t.Errorf("a second up changed the tasks of loki:\nbefore %v\nafter  %v", lokiBefore, after)
	}
	if after := monitoringTasks(t, monAlloy); !slices.Equal(alloyBefore, after) {
		t.Errorf("a second up changed the tasks of alloy:\nbefore %v\nafter  %v", alloyBefore, after)
	}
}

// Criterion 3.
func TestMonitoringDownKeepsTheVolumes(t *testing.T) {
	monUp(t)
	monDown(t)
	if stackListed(t, monStack) {
		t.Errorf("the stack %s is still deployed after down", monStack)
	}
	if networkExists(monNetwork) {
		t.Errorf("the network %s is still there after down", monNetwork)
	}
	if !networkExists(monGrafanaNetwork) {
		t.Errorf("down removed the network %s", monGrafanaNetwork)
	}
	if _, err := docker(30*time.Second, "secret", "inspect", monStack+"_grafana_client_secret"); err != nil {
		t.Errorf("down removed the secret %s_grafana_client_secret: %v", monStack, err)
	}
	for _, volume := range []string{monStack + "_loki-data", monStack + "_alloy-data", monStack + "_grafana-data"} {
		if !volumeExists(volume) {
			t.Errorf("down removed the volume %s", volume)
		}
	}
	// With no stack there, down still exits 0.
	if r := runMonitoring(t, 3*time.Minute, "local", "down"); r.code != 0 {
		t.Errorf("down with no stack exited %d:\n%s", r.code, r.all())
	}
	for _, volume := range []string{monStack + "_loki-data", monStack + "_alloy-data", monStack + "_grafana-data"} {
		if !volumeExists(volume) {
			t.Errorf("the second down removed the volume %s", volume)
		}
	}
}

// Criterion 4.
func TestMonitoringLinesSurviveDownAndUp(t *testing.T) {
	monUp(t)
	id := mustMarkedCall(t)
	query := `{service="backend"} |= "` + id + `"`
	if _, ok := pollEntries(t, 30*time.Second, query, "15m", atLeast(1)); !ok {
		t.Fatalf("the marked line did not reach Loki before down")
	}
	monDown(t)
	monUp(t)
	entries, ok := pollEntries(t, 30*time.Second, query, "15m", atLeast(1))
	if !ok {
		t.Errorf("the line that was in Loki before down is not returned after down and up (%d entries)", len(entries))
	}
}

// Criterion 7.
func TestMonitoringUsageErrorsExit2AndChangeNothing(t *testing.T) {
	monUp(t)
	before := monitoringSnapshot(t)
	cases := map[string][]string{
		"no arguments":          {},
		"an environment alone":  {"local"},
		"an unknown command":    {"local", "restart"},
		"an empty command":      {"local", ""},
		"up with an argument":   {"local", "up", "extra"},
		"down with an argument": {"local", "down", "extra"},
		"logs with no query":    {"local", "logs"},
		"upper case":            {"Local", "up"},
		"upper case down":       {"Local", "down"},
		"a digit first":         {"1local", "down"},
		"a hyphen first":        {"-local", "down"},
		"an underscore":         {"loc_al", "down"},
		"a dot":                 {"local.x", "down"},
		"empty name":            {"", "down"},
		"a space":               {"local x", "down"},
	}
	for name, args := range cases {
		r := runMonitoring(t, time.Minute, args...)
		if r.code != 2 {
			t.Errorf("%s: exit %d, want 2\n%s", name, r.code, r.all())
		}
	}
	if after := monitoringSnapshot(t); after != before {
		t.Errorf("a usage error changed the host:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// Criterion 9.
func TestMonitoringTakesNoDeployLock(t *testing.T) {
	lock := lockConfig("local")
	requireNoConfig(t, lock, "before the test")
	monUp(t)
	id := mustMarkedCall(t)
	if _, ok := pollEntries(t, 30*time.Second, `{service="backend"} |= "`+id+`"`, "15m", atLeast(1)); !ok {
		t.Fatal("the marked line did not reach Loki")
	}

	create := exec.Command("docker", "config", "create", lock, "-")
	create.Stdin = strings.NewReader("held by a test\n")
	if out, err := create.CombinedOutput(); err != nil {
		t.Fatalf("creating the lock: %v\n%s", err, out)
	}
	t.Cleanup(func() { _, _ = docker(30*time.Second, "config", "rm", lock) })
	lockID := strings.TrimSpace(mustDocker(t, "config", "inspect", lock, "--format", "{{.ID}}"))

	if r := runMonitoring(t, 4*time.Minute, "local", "up"); r.code != 0 {
		t.Errorf("up with the deploy lock held exited %d:\n%s", r.code, r.all())
	}
	if r := runMonitoring(t, time.Minute, "local", "logs", "backend", "--limit=1"); r.code != 0 {
		t.Errorf("logs with the deploy lock held exited %d:\n%s", r.code, r.all())
	}
	if r := runMonitoring(t, 3*time.Minute, "local", "down"); r.code != 0 {
		t.Errorf("down with the deploy lock held exited %d:\n%s", r.code, r.all())
	}
	if !configExists(t, lock) {
		t.Fatal("the lock is gone")
	}
	if got := strings.TrimSpace(mustDocker(t, "config", "inspect", lock, "--format", "{{.ID}}")); got != lockID {
		t.Errorf("the lock was replaced: %s, was %s", got, lockID)
	}
}

// Criterion 20.
func TestMonitoringSiteDeployWithMonitoringStopped(t *testing.T) {
	ensureTwoBackendsAtEnd(t)
	monDown(t)
	if out, _, err := deploy(t, 5*time.Minute); err != nil {
		t.Fatalf("deploy with monitoring stopped: %v\n%s", err, out)
	}
	if stackListed(t, monStack) {
		t.Errorf("the deploy started monitoring")
	}
}

// Criterion 21.
func TestMonitoringSiteDeployReplacesNoMonitoringTask(t *testing.T) {
	ensureTwoBackendsAtEnd(t)
	monUp(t)
	lokiBefore, alloyBefore, grafanaBefore := monitoringTasks(t, monLoki), monitoringTasks(t, monAlloy), monitoringTasks(t, monGrafana)
	if out, _, err := deploy(t, 5*time.Minute); err != nil {
		t.Fatalf("deploy with monitoring running: %v\n%s", err, out)
	}
	if after := monitoringTasks(t, monLoki); !slices.Equal(lokiBefore, after) {
		t.Errorf("the deploy changed the tasks of loki:\nbefore %v\nafter  %v", lokiBefore, after)
	}
	if after := monitoringTasks(t, monAlloy); !slices.Equal(alloyBefore, after) {
		t.Errorf("the deploy changed the tasks of alloy:\nbefore %v\nafter  %v", alloyBefore, after)
	}
	if after := monitoringTasks(t, monGrafana); !slices.Equal(grafanaBefore, after) {
		t.Errorf("the deploy changed the tasks of grafana:\nbefore %v\nafter  %v", grafanaBefore, after)
	}
}
