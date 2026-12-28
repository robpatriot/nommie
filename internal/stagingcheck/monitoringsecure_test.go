//go:build staging && monitoring

package stagingcheck

import (
	"bytes"
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMonitoringSecureContainersJoinExactlyTheirNetworks(t *testing.T) {
	monUp(t)
	ids := monIDs(t)
	for service, networks := range map[string][]string{
		monLoki:       {monDefaultNetwork, monLokiNetwork},
		monAlloy:      {monDefaultNetwork},
		monPrometheus: {monDefaultNetwork, monLokiNetwork},
		monGrafana:    {monLokiNetwork, monGrafanaNetwork},
	} {
		requireNetworks(t, service, ids[service], networks...)
	}
	// Nothing else is on any of the three.
	for network, services := range map[string][]string{
		monDefaultNetwork: {monLoki, monAlloy, monPrometheus},
		monLokiNetwork:    {monLoki, monPrometheus, monGrafana},
		monGrafanaNetwork: {monGrafana},
	} {
		want := []string{}
		for _, service := range services {
			want = append(want, ids[service])
		}
		got := strings.Fields(mustDocker(t, "network", "inspect", "--format",
			"{{range $id, $c := .Containers}}{{println $id}}{{end}}", network))
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s holds the containers %v, want those of %v: %v", network, got, services, want)
		}
	}
	for _, network := range []string{monDefaultNetwork, monLokiNetwork} {
		if !describeNetwork(t, network).Internal {
			t.Errorf("%s is not internal", network)
		}
	}
}

// namespaceHasDefaultRoute reads the routes of a container's network
// namespace from a throwaway container of Grafana's image, which has cat
// where Loki's image does not.
func namespaceHasDefaultRoute(t *testing.T, id string) bool {
	t.Helper()
	out := mustDocker(t, "run", "--rm", "--quiet", "--network", "container:"+id,
		"--entrypoint", "cat", listedImage(t, "grafana"), "/proc/net/route")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if header := strings.Fields(lines[0]); len(header) < 8 || header[1] != "Destination" || header[7] != "Mask" {
		t.Fatalf("not a route table of container %s:\n%s", id, out)
	}
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 8 {
			t.Fatalf("unreadable route of container %s: %q", id, line)
		}
		if fields[1] == "00000000" && fields[7] == "00000000" {
			return true
		}
	}
	return false
}

func TestMonitoringSecureAllButGrafanaHaveNoWayOut(t *testing.T) {
	monUp(t)
	for _, service := range []string{monLoki, monAlloy, monPrometheus} {
		if namespaceHasDefaultRoute(t, monContainer(t, service)) {
			t.Errorf("%s has a default route", service)
		}
	}
	// The control: Grafana keeps a way out by the network of its own, so a
	// route is seen where there is one.
	if !namespaceHasDefaultRoute(t, monContainer(t, monGrafana)) {
		t.Error("Grafana has no default route, so the reading proves nothing")
	}
}

// dockerSplit runs docker, which must succeed, and returns its two streams
// apart.
func dockerSplit(t *testing.T, args ...string) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		t.Fatalf("docker %s: %v\n%s\n%s", strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

// The lines are on standard output alone and logcli's notices on standard
// error, the same from a checkout as through the deployer's image.
func TestMonitoringSecureLogsPrintsLinesAloneOnStandardOutput(t *testing.T) {
	monUp(t)
	id := mustMarkedCall(t)
	query := `{service="backend"} |= "` + id + `"`
	if _, ok := pollEntries(t, 30*time.Second, query, "15m", atLeast(1)); !ok {
		t.Fatal("the marked line did not reach Loki")
	}
	args := []string{"local", "logs", query, "--since=15m"}
	r := runMonitoring(t, time.Minute, args...)
	if r.code != 0 {
		t.Fatalf("logs from a checkout: exit %d\n%s", r.code, r.all())
	}
	deployer, deployerNotices := dockerSplit(t,
		deployerArgs(t, []string{"--rm"}, nil, append([]string{"monitoring"}, args...)...)...)

	for from, got := range map[string][2]string{
		"a checkout":   {r.stdout, r.stderr},
		"the deployer": {deployer, deployerNotices},
	} {
		lines := strings.Split(strings.TrimRight(got[0], "\n"), "\n")
		if len(lines) != 1 || !strings.Contains(lines[0], id) {
			t.Errorf("from %s standard output is %q, want the one marked line", from, got[0])
		}
		if strings.TrimSpace(got[1]) == "" {
			t.Errorf("from %s standard error is empty, want logcli's notices", from)
		}
	}
	if r.stdout != deployer {
		t.Errorf("the lines differ:\nfrom a checkout: %q\nfrom the deployer: %q", r.stdout, deployer)
	}
}

// stopLoki leaves the project there, its networks with it, with no container
// of Loki's running, and restores it when the test ends.
func stopLoki(t *testing.T) {
	t.Helper()
	monUp(t)
	t.Cleanup(func() { monUp(t) })
	// A stopped container stays stopped under unless-stopped.
	mustDocker(t, "stop", monContainer(t, monLoki))
	if running := composeContainers(t, monProject, monLoki, false); len(running) != 0 {
		t.Fatalf("Loki's container still runs after docker stop: %v", running)
	}
}

func requireNotRunning(t *testing.T, how string, code int, stdout, stderr string) {
	t.Helper()
	if code != 1 {
		t.Errorf("%s: exit %d, want 1\n%s", how, code, stderr)
	}
	if stdout != "" {
		t.Errorf("%s: standard output is %q, want nothing", how, stdout)
	}
	if !strings.Contains(stderr, "not running") {
		t.Errorf("%s does not say that monitoring is not running:\n%s", how, stderr)
	}
}

func TestMonitoringSecureLogsWithLokiStoppedInAProjectThatIsUp(t *testing.T) {
	stopLoki(t)
	r := runMonitoring(t, time.Minute, "local", "logs", "backend")
	requireNotRunning(t, "logs", r.code, r.stdout, r.stderr)
}

// A container that runs under Loki's project and service and listens on
// nothing stands for a Loki that runs but does not answer.
func TestMonitoringSecureLogsWhileLokiDoesNotAnswer(t *testing.T) {
	stopLoki(t)
	const standIn = "nommie-local-monitoring-test-silent-loki"
	t.Cleanup(func() { _, _ = docker(30*time.Second, "rm", "--force", "--volumes", standIn) })
	mustDocker(t, "run", "--detach", "--quiet", "--name", standIn, "--network", "none",
		"--label", composeProjectLabel+"="+monProject, "--label", composeServiceLabel+"="+monLoki,
		"--entrypoint", "sleep", listedImage(t, "grafana"), "300")

	r := runMonitoring(t, 2*time.Minute, "local", "logs", "backend")
	if r.code != 1 {
		t.Errorf("exit %d, want 1\n%s", r.code, r.all())
	}
	if strings.Contains(r.all(), "not running") {
		t.Errorf("a Loki that does not answer is reported as not running:\n%s", r.all())
	}
	if !strings.Contains(r.stderr, "127.0.0.1:3100") || !strings.Contains(r.stderr, "connection refused") {
		t.Errorf("standard error does not show logcli's own error:\n%s", r.stderr)
	}
}
