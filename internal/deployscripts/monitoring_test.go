package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// These tests run the real deploy/scripts/monitoring against the stand-in for
// docker and read what it asks of Docker.

// monitoringStage is a stage holding the monitoring command and stand-ins for
// the files it reads. The GRAFANA_PORT of each Compose call is recorded.
func monitoringStage(t *testing.T) *stage {
	t.Helper()
	st := newStage(t)
	installScript(t, st.root, "monitoring")
	for _, name := range []string{
		"monitoring.yaml", "loki-config.yaml", "alloy-config.alloy", "prometheus.yaml",
		"grafana.ini", "grafana-datasources.yaml", "grafana-dashboards.yaml", "grafana-dashboard-monitoring.json",
	} {
		st.write("deploy/"+name, "# "+name+"\n", 0o644)
	}
	docker := filepath.Join(st.eng.bin, "docker")
	if err := os.Rename(docker, docker+"-stand-in"); err != nil {
		t.Fatal(err)
	}
	wrapper := `#!/usr/bin/env bash
if [ "${1:-}" = compose ]; then echo "${GRAFANA_PORT-unset}" >> "$DOCKER_STATE/grafana-ports"; fi
exec "$0-stand-in" "$@"
`
	if err := os.WriteFile(docker, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	return st
}

// composeProjects lists the project name each Compose call gave, "" for none.
func composeProjects(st *stage) []string {
	var out []string
	for _, call := range st.eng.calls("compose ") {
		fields := strings.Fields(call)
		project := ""
		for i, f := range fields {
			switch {
			case (f == "-p" || f == "--project-name") && i+1 < len(fields):
				project = fields[i+1]
			case strings.HasPrefix(f, "--project-name="):
				project = strings.TrimPrefix(f, "--project-name=")
			}
		}
		out = append(out, project)
	}
	return out
}

// lastPort is the GRAFANA_PORT the last Compose call was run with.
func lastPort(st *stage) string {
	body, err := os.ReadFile(filepath.Join(st.eng.state, "grafana-ports"))
	if err != nil {
		return ""
	}
	lines := strings.Fields(string(body))
	return lines[len(lines)-1]
}

// Criterion 10: the host's port is 3000 for local, 3001 for staging and 3002
// for production, and up runs Compose as the project
// nommie-<environment>-monitoring.
func TestMonitoringUpGivesEachNamedEnvironmentItsPort(t *testing.T) {
	t.Parallel()
	for environment, port := range map[string]string{"local": "3000", "staging": "3001", "production": "3002", "check": "3003"} {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := monitoringStage(t)
			res := st.run("", "monitoring", environment, "up")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got := lastPort(st); got != port {
				t.Errorf("Compose was run with GRAFANA_PORT %q; want %s", got, port)
			}
			projects := composeProjects(st)
			want := "nommie-" + environment + "-monitoring"
			if len(projects) == 0 || slices.ContainsFunc(projects, func(p string) bool { return p != want }) {
				t.Errorf("Compose was given the projects %q; want %s in each call", projects, want)
			}
		})
	}
}

// Criterion 10: any environment but local, staging and production has port
// 3003, names that resemble those included.
func TestMonitoringUpGivesAnyOtherEnvironmentPort3003(t *testing.T) {
	t.Parallel()
	st := monitoringStage(t)
	rapid.Check(t, func(rt *rapid.T) {
		environment := rapid.OneOf(
			rapid.StringMatching(`[a-z][a-z0-9-]{0,12}`),
			rapid.StringMatching(`(local|staging|production)[a-z0-9-]{1,4}`),
		).Filter(func(s string) bool {
			return s != "local" && s != "staging" && s != "production"
		}).Draw(rt, "environment")
		res := st.run("", "monitoring", environment, "up")
		if res.code != 0 {
			rt.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if got := lastPort(st); got != "3003" {
			rt.Fatalf("%s: GRAFANA_PORT %q; want 3003", environment, got)
		}
		projects := composeProjects(st)
		if want := "nommie-" + environment + "-monitoring"; len(projects) == 0 || projects[len(projects)-1] != want {
			rt.Fatalf("%s: projects %q; want the last %s", environment, projects, want)
		}
	})
}

// swarmChanges are the docker commands that create, change or remove a Swarm
// stack, service, secret, config or network.
var swarmChanges = []string{
	"stack deploy", "stack rm", "stack up", "stack down",
	"service create", "service update", "service rm", "service scale", "service rollback",
	"secret create", "secret rm",
	"config create", "config rm",
	"network create", "network rm", "network connect", "network disconnect", "network prune",
}

// Criterion 8: up and down create, change and remove no Swarm stack, service,
// secret, config or network. down runs Compose as the environment's project.
func TestMonitoringUpAndDownChangeNothingOfSwarms(t *testing.T) {
	t.Parallel()
	for _, environment := range []string{"local", "staging", "production", "check"} {
		for _, command := range []string{"up", "down"} {
			t.Run(environment+" "+command, func(t *testing.T) {
				t.Parallel()
				st := monitoringStage(t)
				res := st.run("", "monitoring", environment, command)
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				for _, change := range swarmChanges {
					if calls := st.eng.calls(change); len(calls) != 0 {
						t.Errorf("%s ran %v", command, calls)
					}
				}
				want := "nommie-" + environment + "-monitoring"
				projects := composeProjects(st)
				if len(projects) == 0 || slices.ContainsFunc(projects, func(p string) bool { return p != want }) {
					t.Errorf("Compose was given the projects %q; want %s in each call", projects, want)
				}
			})
		}
	}
}

// Criterion 7: a usage error exits 2 and changes nothing.
func TestMonitoringUsageErrors(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		nil,
		{"local"},
		{"", "up"},
		{"Local", "up"},
		{"1local", "up"},
		{"-local", "up"},
		{"lo_cal", "up"},
		{"local", "start"},
		{"local", ""},
		{"local", "up", "extra"},
		{"local", "down", "extra"},
		{"local", "down", "--volumes"},
		{"local", "logs"},
	} {
		t.Run(strings.Join(args, ","), func(t *testing.T) {
			t.Parallel()
			st := monitoringStage(t)
			if res := st.run("", "monitoring", args...); res.code != 2 {
				t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
			}
			if calls := st.eng.calls(""); slices.ContainsFunc(calls, func(c string) bool { return c != "" }) {
				t.Errorf("args %q: docker was run: %v", args, calls)
			}
		})
	}
}
