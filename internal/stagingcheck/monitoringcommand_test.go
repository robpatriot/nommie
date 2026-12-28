//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func networkExists(name string) bool {
	_, err := docker(30*time.Second, "network", "inspect", name)
	return err == nil
}

func volumeExists(name string) bool {
	_, err := docker(30*time.Second, "volume", "inspect", name)
	return err == nil
}

// requireAllReady fails unless the project has exactly the containers of Loki,
// Alloy, Prometheus and Grafana, all running, Loki, Prometheus and Grafana
// healthy and Alloy ready.
func requireAllReady(t *testing.T) {
	t.Helper()
	if all := composeContainers(t, monProject, "", true); len(all) != len(monServices) {
		t.Errorf("the project %s has %d containers, want %d: %v", monProject, len(all), len(monServices), all)
	}
	for _, service := range monServices {
		id := monContainer(t, service)
		if state := inspectFormat(t, id, "{{.State.Status}}"); state != "running" {
			t.Errorf("%s is %s, want running", service, state)
		}
	}
	for _, service := range []string{monLoki, monPrometheus, monGrafana} {
		if health := inspectFormat(t, monContainer(t, service), "{{.State.Health.Status}}"); health != "healthy" {
			t.Errorf("%s is %s, want healthy", service, health)
		}
	}
	// Alloy's own page, which answers 200 only when it is ready.
	if out, err := wgetFrom(t, monContainer(t, monAlloy), "http://127.0.0.1:12345/-/ready"); err != nil {
		t.Errorf("Alloy is not ready: %v\n%s", err, out)
	}
}

func TestMonitoringUpStartsFourContainersAndWaitsForThem(t *testing.T) {
	monDown(t)
	monUp(t)
	// Right after up: a query and Grafana's health are answered at once.
	if _, err := logcli(t, "labels", "--since=1m"); err != nil {
		t.Errorf("Loki does not answer right after up: %v", err)
	}
	requireGrafanaHealthy(t)
	requireAllReady(t)
}

func TestMonitoringUpTwiceReplacesNothing(t *testing.T) {
	monUp(t)
	before := composeContainers(t, monProject, "", true)
	monUp(t)
	if after := composeContainers(t, monProject, "", true); !slices.Equal(before, after) {
		t.Errorf("a second up changed the containers:\nbefore %v\nafter  %v", before, after)
	}
}

func TestMonitoringUpReplacesOnlyTheReaderOfAChangedFile(t *testing.T) {
	monUp(t)
	t.Cleanup(func() { monUp(t) })
	folder := copiedDeploy(t)
	upFromCopy := func() {
		t.Helper()
		if r := runMonitoringIn(t, folder, 5*time.Minute, "local", "up"); r.code != 0 {
			t.Fatalf("up from a copy of deploy/ exited %d:\n%s", r.code, r.all())
		}
	}
	upFromCopy()

	for _, c := range []struct{ file, comment, reader, inContainer string }{
		{"loki-config.yaml", "#", monLoki, "/etc/loki/config.yaml"},
		{"alloy-config.alloy", "//", monAlloy, "/etc/alloy/config.alloy"},
		{"grafana.ini", "#", monGrafana, "/etc/grafana/grafana.ini"},
		{"grafana-datasources.yaml", "#", monGrafana, "/etc/grafana/provisioning/datasources/loki.yaml"},
		{"prometheus.yaml", "#", monPrometheus, "/etc/prometheus/prometheus.yaml"},
		{"grafana-dashboards.yaml", "#", monGrafana, "/etc/grafana/provisioning/dashboards/nommie.yaml"},
		// JSON has no comments: this one's description is edited.
		{"grafana-dashboard-monitoring.json", "", monGrafana, "/etc/grafana/dashboards/monitoring.json"},
	} {
		before := monIDs(t)
		marker := newMarker(t)
		if c.comment == "" {
			setDescription(t, filepath.Join(folder, c.file), marker)
		} else {
			appendToFile(t, filepath.Join(folder, c.file), "\n"+c.comment+" "+marker+"\n")
		}
		upFromCopy()
		after := monIDs(t)

		want := maps.Clone(before)
		want[c.reader] = after[c.reader]
		if after[c.reader] == before[c.reader] {
			t.Errorf("a change of %s did not replace %s", c.file, c.reader)
		}
		if !maps.Equal(after, want) {
			t.Errorf("a change of %s replaced more than %s:\nbefore %v\nafter  %v", c.file, c.reader, before, after)
		}
		// The new contents reached the container, which may have no shell:
		// docker cp writes it to standard output as an archive.
		if out := mustDocker(t, "cp", after[c.reader]+":"+c.inContainer, "-"); !strings.Contains(out, marker) {
			t.Errorf("%s does not hold the new contents of %s", c.reader, c.file)
		}
		if c.comment == "" {
			requireServedDescription(t, marker)
		}
	}
}

// setDescription changes the description of the dashboard in a file.
func setDescription(t *testing.T, path, description string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var dashboard map[string]any
	if err := json.Unmarshal(b, &dashboard); err != nil {
		t.Fatalf("the dashboard's file is not JSON: %v", err)
	}
	dashboard["description"] = description
	if b, err = json.MarshalIndent(dashboard, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// requireServedDescription waits until Grafana serves the dashboard with the
// description.
func requireServedDescription(t *testing.T, description string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		got := requireMonitoringDashboard(t)["description"]
		if got == description {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("Grafana serves the description %v, want %s", got, description)
			return
		}
		time.Sleep(2 * time.Second)
	}
}

// A Loki whose configuration does not parse never becomes ready.
func brokenLokiDeploy(t *testing.T) (folder, marker string) {
	t.Helper()
	folder = copiedDeploy(t)
	marker = "nommie_" + newMarker(t)
	appendToFile(t, filepath.Join(folder, "loki-config.yaml"), "\n"+marker+": true\n")
	return folder, marker
}

func TestMonitoringUpPrintsTheLogOfAContainerThatDoesNotBecomeReady(t *testing.T) {
	const environment = "monfail"
	ownEnvironment(t, environment)
	folder, marker := brokenLokiDeploy(t)

	r := runMonitoringIn(t, folder, 5*time.Minute, environment, "up")
	if r.code != 1 {
		t.Errorf("up with a Loki that cannot start exited %d, want 1\n%s", r.code, r.all())
	}
	ids := composeContainers(t, projectOf(environment), monLoki, true)
	if len(ids) != 1 {
		t.Fatalf("Loki's containers of %s: %v, want one", environment, ids)
	}
	// The control: the marker is what Loki itself logged.
	if log := mustDocker(t, "logs", "--tail", "30", ids[0]); !strings.Contains(log, marker) {
		t.Fatalf("Loki's log does not name the planted field %s:\n%s", marker, log)
	}
	if !strings.Contains(r.stderr, marker) {
		t.Errorf("standard error does not hold the end of Loki's log:\n%s", r.stderr)
	}
	if strings.Contains(r.stdout, marker) {
		t.Errorf("Loki's log is on standard output:\n%s", r.stdout)
	}
}

// Each environment's Grafana takes a port of its own. A Loki that cannot start
// keeps each up short: Grafana's container is made with its port all the same.
// local's port is read on the running project.
func TestMonitoringGrafanasPortFollowsTheEnvironment(t *testing.T) {
	for _, c := range []struct{ environment, port string }{
		{"staging", "3001"},
		{"production", "3002"},
		{"monport", "3003"},
	} {
		t.Run(c.environment, func(t *testing.T) {
			ownEnvironment(t, c.environment)
			folder, _ := brokenLokiDeploy(t)
			r := runMonitoringIn(t, folder, 5*time.Minute, c.environment, "up")
			ids := composeContainers(t, projectOf(c.environment), monGrafana, true)
			if len(ids) != 1 {
				t.Fatalf("Grafana's containers: %v, want one; up exited %d:\n%s", ids, r.code, r.all())
			}
			got := portBindings(t, ids[0], "{{json .HostConfig.PortBindings}}")
			want := []string{"3000/tcp 127.0.0.1:" + c.port}
			if !slices.Equal(got, want) {
				t.Errorf("Grafana's published ports are %v, want %v", got, want)
			}
		})
	}
}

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
