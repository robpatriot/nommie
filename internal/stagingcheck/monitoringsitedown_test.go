//go:build staging && monitoring

package stagingcheck

import (
	"context"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// runStagingScript runs scripts/staging with the argument and extra
// environment, within the limit, and returns what it printed.
func runStagingScript(t *testing.T, limit time.Duration, env []string, arg string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(repoRoot(t), "scripts", "staging"), arg)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), env...)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// leaveTwoBackendsAtEnd makes sure, when the test ends, that local staging is
// up with two backends, bringing it up when the test left it down.
func leaveTwoBackendsAtEnd(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		out, _ := docker(30*time.Second, "service", "ls", "--filter", "name="+backendService, "--format", "{{.Name}} {{.Replicas}}")
		if strings.Contains(out, backendService+" 2/2") {
			return
		}
		if out, err := runStagingScript(t, 15*time.Minute, []string{"BACKEND_REPLICAS=2"}, "up"); err != nil {
			t.Errorf("bringing local staging up with two backends at the end: %v\n%s", err, out)
		}
	})
}

// requireSiteAnswers waits up to the limit for the site's /api/version to
// answer 200.
func requireSiteAnswers(t *testing.T, limit time.Duration) {
	t.Helper()
	status := 0
	for deadline := time.Now().Add(limit); ; time.Sleep(2 * time.Second) {
		resp, err := newClient(nil).Get(siteURL + "/api/version")
		if err == nil {
			status = resp.StatusCode
			_ = resp.Body.Close()
		}
		if status == http.StatusOK || time.Now().After(deadline) {
			break
		}
	}
	if status != http.StatusOK {
		t.Errorf("GET %s/api/version answered %d, want 200", siteURL, status)
	}
}

// Criterion 23.
func TestMonitoringStartsWithNoSite(t *testing.T) {
	const (
		env     = "nosuchenv"
		stack   = "nommie-" + env + "-monitoring"
		network = "nommie-" + env + "-grafana"
	)
	t.Cleanup(func() {
		_ = runMonitoring(t, 3*time.Minute, env, "down")
		for _, volume := range []string{stack + "_loki-data", stack + "_alloy-data", stack + "_grafana-data"} {
			if err := removeWithin(time.Minute, "volume", "rm", volume); err != nil {
				t.Errorf("removing the volume: %v", err)
			}
		}
		if err := removeWithin(time.Minute, "network", "rm", network); err != nil {
			t.Errorf("removing the network: %v", err)
		}
	})
	if r := runMonitoring(t, 5*time.Minute, env, "up"); r.code != 0 {
		t.Fatalf("deploy/monitoring %s up exited %d:\n%s", env, r.code, r.all())
	}
	if !networkExists(network) {
		t.Errorf("up made no network %s", network)
	}
	for service, want := range map[string]string{stack + "_loki": "1/1", stack + "_alloy": "1/1", stack + "_grafana": "0/0"} {
		if got := replicas(t, service); got != want {
			t.Errorf("%s replicas = %s, want %s", service, got, want)
		}
	}
	if r := runMonitoring(t, 3*time.Minute, env, "down"); r.code != 0 {
		t.Errorf("deploy/monitoring %s down exited %d:\n%s", env, r.code, r.all())
	}
}

// Criterion 24.
func TestMonitoringSiteGoesDownAndComesBackUnderRunningMonitoring(t *testing.T) {
	leaveTwoBackendsAtEnd(t)
	monUp(t)
	before := monitoringTasks(t, monGrafana)

	if out, err := runStagingScript(t, 5*time.Minute, nil, "down"); err != nil {
		t.Fatalf("scripts/staging down: %v\n%s", err, out)
	}
	stacks := strings.Fields(mustDocker(t, "stack", "ls", "--format", "{{.Name}}"))
	for _, stack := range []string{"nommie-local", "nommie-local-migrate", "nommie-local-publish"} {
		if slices.Contains(stacks, stack) {
			t.Errorf("the stack %s remains after scripts/staging down", stack)
		}
	}
	if got := replicas(t, monGrafana); got != "1/1" {
		t.Errorf("Grafana replicas = %s with the site down, want 1/1", got)
	}
	if after := monitoringTasks(t, monGrafana); !slices.Equal(before, after) {
		t.Errorf("the site's going down changed the tasks of grafana:\nbefore %v\nafter  %v", before, after)
	}
	if !networkExists(monGrafanaNetwork) {
		t.Errorf("the network %s is gone with the site down", monGrafanaNetwork)
	}

	if out, err := runStagingScript(t, 15*time.Minute, []string{"BACKEND_REPLICAS=2"}, "up"); err != nil {
		t.Fatalf("scripts/staging up: %v\n%s", err, out)
	}
	deadline := time.Now().Add(60 * time.Second)
	status := 0
	for ; ; time.Sleep(2 * time.Second) {
		resp, err := newClient(nil).Get(grafanaURL + "/api/health")
		if err == nil {
			status = resp.StatusCode
			_ = resp.Body.Close()
		}
		if status == http.StatusOK || time.Now().After(deadline) {
			break
		}
	}
	if status != http.StatusOK {
		t.Errorf("GET %s/api/health after the site came back answered %d, want 200", grafanaURL, status)
	}
	if after := monitoringTasks(t, monGrafana); !slices.Equal(before, after) {
		t.Errorf("the site's coming back changed the tasks of grafana:\nbefore %v\nafter  %v", before, after)
	}
}

// Criterion 30.
func TestMonitoringResetRemovesTheSharedNetwork(t *testing.T) {
	leaveTwoBackendsAtEnd(t)
	monDown(t)
	if out, err := runStagingScript(t, 5*time.Minute, nil, "down"); err != nil {
		t.Fatalf("scripts/staging down: %v\n%s", err, out)
	}
	if out, err := runStagingScript(t, 10*time.Minute, nil, "reset"); err != nil {
		t.Fatalf("scripts/staging reset: %v\n%s", err, out)
	}
	if networkExists(monGrafanaNetwork) {
		t.Errorf("the network %s remains after scripts/staging reset", monGrafanaNetwork)
	}
	if out, err := runStagingScript(t, 15*time.Minute, []string{"BACKEND_REPLICAS=2"}, "up"); err != nil {
		t.Fatalf("scripts/staging up: %v\n%s", err, out)
	}
	if !networkExists(monGrafanaNetwork) {
		t.Errorf("the network %s does not exist after scripts/staging up", monGrafanaNetwork)
	}
	requireSiteAnswers(t, 60*time.Second)
}
