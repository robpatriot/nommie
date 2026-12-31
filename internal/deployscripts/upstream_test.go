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

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/deployer/stack"
)

// upstreamNames are the stages deploy/Dockerfile.upstream holds.
var upstreamNames = []string{"postgres", "loki", "alloy", "prometheus", "grafana", "logcli", "golang", "trivy"}

// taggedAndPinned is a reference with both a tag and a digest.
var taggedAndPinned = regexp.MustCompile(`^[^@\s]+:[A-Za-z0-9_][A-Za-z0-9_.-]*@sha256:[0-9a-f]{64}$`)

// upstreamList reads the real list's "FROM <reference> AS <name>" lines.
func upstreamList(t *testing.T) map[string]string {
	t.Helper()
	refs := map[string]string{}
	for _, line := range strings.Split(readUpstreamList(t), "\n") {
		f := strings.Fields(line)
		if len(f) == 4 && f[0] == "FROM" && f[2] == "AS" {
			refs[f[3]] = f[1]
		}
	}
	return refs
}

// upstreamImage is what deploy/scripts/upstream prints for a name.
func upstreamImage(t *testing.T, name string) string {
	t.Helper()
	readFiles(t, repoRoot(t), "deploy/scripts/upstream", "deploy/Dockerfile.upstream")
	res := run(repoRoot(t), baseEnv(t.TempDir()), "", filepath.Join(repoRoot(t), "deploy", "scripts", "upstream"), name)
	if res.code != 0 {
		t.Fatalf("upstream %s: exit %d: %s", name, res.code, res.stderr)
	}
	return strings.TrimSuffix(res.stdout, "\n")
}

// Criteria 2 and 3: each name of the list prints its reference and nothing
// else, with a tag and a digest.
func TestUpstreamPrintsTheListsReferences(t *testing.T) {
	t.Parallel()
	script := filepath.Join(repoRoot(t), "deploy", "scripts", "upstream")
	readFiles(t, repoRoot(t), "deploy/scripts/upstream")
	list := upstreamList(t)
	for _, name := range upstreamNames {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, ok := list[name]
			if !ok {
				t.Fatalf("deploy/Dockerfile.upstream has no stage %s", name)
			}
			res := run(repoRoot(t), baseEnv(t.TempDir()), "", script, name)
			if res.code != 0 || res.stdout != want+"\n" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 0 and %q", res.code, res.stdout, res.stderr, want+"\n")
			}
			if !taggedAndPinned.MatchString(want) {
				t.Errorf("%q has not both a tag and a digest", want)
			}
		})
	}
}

// Criterion 2: a name the list does not hold exits 1, naming it; no argument,
// or more than one, exits 2.
func TestUpstreamRefusals(t *testing.T) {
	t.Parallel()
	script := filepath.Join(repoRoot(t), "deploy", "scripts", "upstream")
	readFiles(t, repoRoot(t), "deploy/scripts/upstream", "deploy/Dockerfile.upstream")
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"an unknown name", []string{"nginx"}, 1},
		{"the start of a name", []string{"postgre"}, 1},
		{"a name and more", []string{"loki2"}, 1},
		{"a pattern", []string{".*"}, 1},
		{"an image rather than its name", []string{"grafana/loki"}, 1},
		{"the word AS", []string{"AS"}, 1},
		{"no argument", nil, 2},
		{"two names", []string{"loki", "alloy"}, 2},
		{"a name twice", []string{"loki", "loki"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := run(repoRoot(t), baseEnv(t.TempDir()), "", script, tc.args...)
			if res.code != tc.code || res.stdout != "" {
				t.Errorf("upstream %q: exit %d, stdout %q; want %d and nothing", tc.args, res.code, res.stdout, tc.code)
			}
			if tc.code == 1 && !strings.Contains(res.stderr, tc.args[0]) {
				t.Errorf("stderr %q does not name %s", res.stderr, tc.args[0])
			}
		})
	}
}

// Criterion 2 for any list: the reference printed is that of the stage of the
// name asked for.
func TestUpstreamReadsAnyList(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := installScript(t, dir, "upstream")
	env := baseEnv(dir)
	rapid.Check(t, func(rt *rapid.T) {
		names := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,6}`), 1, 8, rapid.ID[string]).Draw(rt, "names")
		held := rapid.IntRange(1, len(names)).Draw(rt, "held")
		list := "# FROM commented:1 AS " + names[0] + "\n\n"
		refs := map[string]string{}
		for i, name := range names[:held] {
			ref := rapid.StringMatching(`([a-z]{1,5}/)?[a-z]{1,6}:v?[0-9]{1,2}\.[0-9]@sha256:[0-9a-f]{64}`).Draw(rt, "ref")
			refs[name] = ref
			list += "FROM " + ref + " AS " + name + "\n"
			if i%2 == 0 {
				list += "# a comment\n"
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "deploy", "Dockerfile.upstream"), []byte(list), 0o644); err != nil {
			rt.Fatal(err)
		}
		asked := rapid.SampledFrom(names).Draw(rt, "asked")
		res := run(dir, env, "", script, asked)
		want, ok := refs[asked]
		switch {
		case ok && (res.code != 0 || res.stdout != want+"\n"):
			rt.Fatalf("%s of\n%s: exit %d, %q; want %q", asked, list, res.code, res.stdout, want)
		case !ok && (res.code != 1 || res.stdout != "" || !strings.Contains(res.stderr, asked)):
			rt.Fatalf("%s of\n%s: exit %d, %q, %q; want 1 naming it", asked, list, res.code, res.stdout, res.stderr)
		}
	})
}

// A deploy reads the list in Go, and monitoring asks the script: the two give
// the same image for every stage.
func TestTheProgramAndTheScriptReadTheSameList(t *testing.T) {
	t.Parallel()
	list := readUpstreamList(t)
	stages := upstreamList(t)
	if len(stages) < len(upstreamNames) {
		t.Fatalf("the list holds the stages %v; want at least %q", stages, upstreamNames)
	}
	for name := range stages {
		want := upstreamImage(t, name)
		if got, found := stack.Upstream(list, name); !found || got != want {
			t.Errorf("stage %s: the program gives %q (%v), the script %q", name, got, found, want)
		}
	}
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
