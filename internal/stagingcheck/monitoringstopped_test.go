//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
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
	if left := mustDocker(t, "network", "ls", "--quiet", "--filter", "label="+composeProjectLabel+"="+monProject); left != "" {
		t.Errorf("down left networks:\n%s", left)
	}
	for _, volume := range monVolumes {
		if out, err := docker(30*time.Second, "volume", "inspect", volume); err != nil {
			t.Errorf("down removed the volume %s: %v\n%s", volume, err, out)
		}
	}
}

// The deployer's container has the Docker socket and no other mount
// (deployerArgs), so its commands have the files of its image alone.
func TestMonitoringThroughTheDeployerKeepsWhatIsStored(t *testing.T) {
	monDown(t)
	deployer := func(args ...string) string {
		t.Helper()
		out, err := runDeployer(t, 5*time.Minute, nil, append([]string{"monitoring", "local"}, args...)...)
		if err != nil {
			t.Fatalf("the deployer's monitoring local %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}

	deployer("up")
	id := mustMarkedCall(t)
	query := `{service="backend"} |= "` + id + `"`
	if _, ok := pollEntries(t, 30*time.Second, query, "30m", atLeast(1)); !ok {
		t.Fatal("the marked line did not reach Loki")
	}
	if out := deployer("logs", query, "--since=30m"); !strings.Contains(out, id) {
		t.Errorf("the deployer's logs do not print the marked line:\n%s", out)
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

	deployer("down")
	requireDown(t)

	deployer("up")
	if _, ok := pollEntries(t, 30*time.Second, query, "30m", atLeast(1)); !ok {
		t.Error("the line logged before down is not found after the next up")
	}
	// A window of a second that ends at the sample's own time.
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		series, err := promQuery(t, up+"[1s]", sampled.String())
		if err == nil && len(series) == 1 && slices.ContainsFunc(series[0].Values, func(v []any) bool { return v[0] == sampled }) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the sample stored at %s before down is not returned after the next up: %v, %v", sampled, series, err)
		}
	}
}

func TestMonitoringLogsWhenNotRunning(t *testing.T) {
	monDown(t)
	r := runMonitoring(t, time.Minute, "local", "logs", "backend")
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "not running") {
		t.Errorf("logs with monitoring down: exit %d, standard output %q, standard error %q; want 1, nothing, and that it is not running",
			r.code, r.stdout, r.stderr)
	}
}
