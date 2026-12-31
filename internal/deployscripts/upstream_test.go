package deployscripts_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/stack"
)

// upstreamImage is the image that deploy/Dockerfile.upstream gives a name.
func upstreamImage(t *testing.T, name string) string {
	t.Helper()
	image, found := stack.Upstream(readUpstreamList(t), name)
	if !found {
		t.Fatalf("deploy/Dockerfile.upstream has no stage %s", name)
	}
	return image
}

// renderImages renders a stack file of deploy/ with `docker stack config`,
// or monitoring.yaml, a Compose project, with `docker compose config`, neither
// of which needs a daemon, with these image variables and no others, and
// returns the images it names.
func renderImages(t *testing.T, file string, images map[string]string) (names []string, out string, err error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	args := []string{"stack", "config", "-c", file}
	if file == "monitoring.yaml" {
		args = []string{"compose", "--project-name", "nommie-check-monitoring", "--file", file, "config"}
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = filepath.Join(repoRoot(t), "deploy")
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); !strings.HasSuffix(name, "_IMAGE") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env,
		"IMAGE_PREFIX=", "IMAGE_TAG=tag", "CADDY_TAG=caddytag", "BACKEND_REPLICAS=1",
		"STACK=nommie-check", "DEPLOY_ENVIRONMENT=check", "POLLER_REPLICAS=0",
		"LOKI_CONFIG=check", "ALLOY_CONFIG=check", "GRAFANA_CONFIG=check", "GRAFANA_DATASOURCES=check",
		"LOKI_CONFIG_HASH=check", "ALLOY_CONFIG_HASH=check", "GRAFANA_CONFIG_HASH=check",
		"PROMETHEUS_CONFIG=check", "PROMETHEUS_CONFIG_HASH=check",
		"GRAFANA_DASHBOARDS=check", "GRAFANA_DASHBOARD_MONITORING=check",
		"GRAFANA_PORT=3003", "EDGE_SUBNET=192.0.2.0/24")
	for name, value := range images {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.WaitDelay = 5 * time.Second
	body, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		return nil, string(exit.Stderr), err
	}
	for _, m := range regexp.MustCompile(`(?m)^\s+image: "?([^"\s]+)"?$`).FindAllStringSubmatch(string(body), -1) {
		names = append(names, m[1])
	}
	return names, string(body), err
}

// Criterion 4: the stacks name exactly the list's references, and do not
// render without any variable they use.
func TestStacksNameTheListsImages(t *testing.T) {
	t.Parallel()
	readFiles(t, repoRoot(t), "deploy/postgres.yaml", "deploy/stack.yaml", "deploy/monitoring.yaml")
	for _, tc := range []struct {
		file string
		// the list's stages, by the variable that carries each
		variables map[string]string
	}{
		{"postgres.yaml", map[string]string{"POSTGRES_IMAGE": "postgres"}},
		{"stack.yaml", map[string]string{}},
		{"monitoring.yaml", map[string]string{
			"LOKI_IMAGE": "loki", "ALLOY_IMAGE": "alloy", "PROMETHEUS_IMAGE": "prometheus", "GRAFANA_IMAGE": "grafana",
		}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			t.Parallel()
			images := map[string]string{}
			var want []string
			for variable, name := range tc.variables {
				images[variable] = upstreamImage(t, name)
				want = append(want, images[variable])
			}
			names, out, err := renderImages(t, tc.file, images)
			if err != nil {
				t.Fatalf("rendering %s: %v\n%s", tc.file, err, out)
			}
			// This project's own images are beside them.
			outside := slices.DeleteFunc(names, func(n string) bool { return strings.HasPrefix(n, "nommie-") })
			slices.Sort(outside)
			slices.Sort(want)
			if !slices.Equal(outside, want) {
				t.Errorf("%s names %q, want %q", tc.file, outside, want)
			}

			for variable := range tc.variables {
				for _, state := range []string{"unset", "empty"} {
					without := map[string]string{}
					for k, v := range images {
						without[k] = v
					}
					delete(without, variable)
					if state == "empty" {
						without[variable] = ""
					}
					_, out, err := renderImages(t, tc.file, without)
					if err == nil {
						t.Errorf("%s rendered with %s %s", tc.file, variable, state)
					} else if !strings.Contains(out, variable) {
						t.Errorf("%s with %s %s: %s; want the variable named", tc.file, variable, state, out)
					}
				}
			}
		})
	}
}
