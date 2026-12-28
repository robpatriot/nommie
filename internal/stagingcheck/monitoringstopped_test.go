//go:build staging && monitoring

package stagingcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// requireDown fails unless the project has no container and no network left,
// and keeps its volumes.
func requireDown(t *testing.T) {
	t.Helper()
	if left := composeContainers(t, monProject, "", true); len(left) != 0 {
		t.Errorf("down left containers: %v", left)
	}
	for _, network := range []string{monDefaultNetwork, monLokiNetwork, monGrafanaNetwork} {
		if networkExists(network) {
			t.Errorf("down left the network %s", network)
		}
	}
	for _, volume := range monVolumes {
		if !volumeExists(volume) {
			t.Errorf("down removed the volume %s", volume)
		}
	}
}

func TestMonitoringDownKeepsTheVolumesAndTheirLines(t *testing.T) {
	monUp(t)
	id := mustMarkedCall(t)
	query := `{service="backend"} |= "` + id + `"`
	if _, ok := pollEntries(t, 30*time.Second, query, "30m", atLeast(1)); !ok {
		t.Fatal("the marked line did not reach Loki")
	}
	const up = `up{job="prometheus"}`
	stored, ok := pollProm(t, time.Now().Add(90*time.Second), up+"[5m]", anySeries)
	if !ok || len(stored[0].Values) == 0 {
		t.Fatal("Prometheus holds no sample of up")
	}
	sampled, ok := stored[0].Values[len(stored[0].Values)-1][0].(json.Number)
	if !ok {
		t.Fatalf("a sample's time is not a number: %v", stored[0].Values)
	}
	monDown(t)
	requireDown(t)
	// With nothing running, down still exits 0.
	if r := runMonitoring(t, 3*time.Minute, "local", "down"); r.code != 0 {
		t.Errorf("down with nothing running exited %d:\n%s", r.code, r.all())
	}
	requireDown(t)

	monUp(t)
	if _, ok := pollEntries(t, 30*time.Second, query, "30m", atLeast(1)); !ok {
		t.Error("the line logged before down is not found after the next up")
	}
	// A window of a second that ends at the sample's own time.
	var last []promSeries
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		series, err := promQuery(t, up+"[1s]", sampled.String())
		last = series
		if err == nil && len(series) == 1 && slices.ContainsFunc(series[0].Values, func(v []any) bool { return v[0] == sampled }) {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("the sample stored at %s before down is not returned after the next up: %v, %v", sampled, last, err)
			return
		}
	}
}

func TestMonitoringLogsWhenNotRunning(t *testing.T) {
	monDown(t)
	for _, arg := range []string{"backend", `{service="caddy"}`} {
		r := runMonitoring(t, time.Minute, "local", "logs", arg)
		requireNotRunning(t, "logs "+arg, r.code, r.stdout, r.stderr)
	}
}

func TestMonitoringLogsThroughTheDeployerWhenNotRunning(t *testing.T) {
	monDown(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker",
		deployerArgs(t, []string{"--rm"}, nil, "monitoring", "local", "logs", "backend")...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("the deployer's logs with monitoring down: %v, want exit 1\n%s", err, stderr.String())
	}
	requireNotRunning(t, "logs through the deployer", exit.ExitCode(), stdout.String(), stderr.String())
}

// The deployer's container has the Docker socket and no other mount
// (deployerArgs), so up and down have the files of its image alone.
func TestMonitoringUpAndDownThroughTheDeployer(t *testing.T) {
	monDown(t)
	out, err := runDeployer(t, 5*time.Minute, nil, "monitoring", "local", "up")
	if err != nil {
		t.Fatalf("the deployer's monitoring up: %v\n%s", err, out)
	}
	requireAllReady(t)
	requireMonitoringDashboard(t)
	if _, err := logcli(t, "labels", "--since=1m"); err != nil {
		t.Errorf("Loki does not answer right after the deployer's up: %v", err)
	}
	requireGrafanaHealthy(t)

	out, err = runDeployer(t, 3*time.Minute, nil, "monitoring", "local", "down")
	if err != nil {
		t.Fatalf("the deployer's monitoring down: %v\n%s", err, out)
	}
	requireDown(t)
	out, err = runDeployer(t, 3*time.Minute, nil, "monitoring", "local", "down")
	if err != nil {
		t.Errorf("the deployer's down with nothing running: %v\n%s", err, out)
	}
}

// pageAndAPI is what the site says of its page and of its API.
func pageAndAPI(t *testing.T) string {
	t.Helper()
	var all []string
	for _, path := range []string{"/", "/api/version"} {
		resp, body := getBody(t, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s answered %d, want 200", path, resp.StatusCode)
		}
		all = append(all, path+" "+resp.Status+"\n"+body)
	}
	return strings.Join(all, "\n")
}

func TestMonitoringLeavesTheSiteAndSwarmAlone(t *testing.T) {
	monUp(t)
	answers := pageAndAPI(t)
	swarm := swarmSnapshot(t)
	requireSwarmAsBefore := func(after string) {
		t.Helper()
		if got := swarmSnapshot(t); got != swarm {
			t.Errorf("%s changed what there is of Swarm's:\nbefore:\n%s\nafter:\n%s", after, swarm, got)
		}
	}

	monDown(t)
	requireSwarmAsBefore("down")
	if got := pageAndAPI(t); got != answers {
		t.Errorf("the site answers otherwise with monitoring down:\nup:\n%s\ndown:\n%s", answers, got)
	}
	monUp(t)
	requireSwarmAsBefore("up")
}
