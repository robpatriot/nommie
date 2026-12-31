package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests run a whole deploy against the stand-in for
// docker and read what it does about the edge network.

func edgeOf(environment string) string { return "nommie-" + environment + "_edge" }

// recordEdgeSubnet wraps the stand-in for docker so that each `stack deploy`
// also records the EDGE_SUBNET it was run with.
func recordEdgeSubnet(t *testing.T, st *stage) {
	t.Helper()
	docker := filepath.Join(st.eng.bin, "docker")
	if err := os.Rename(docker, docker+"-stand-in"); err != nil {
		t.Fatal(err)
	}
	wrapper := `#!/usr/bin/env bash
if [ "${1:-} ${2:-}" = "stack deploy" ]; then echo "${EDGE_SUBNET-unset} $*" >> "$DOCKER_STATE/edge-deploys"; fi
exec "$0-stand-in" "$@"
`
	if err := os.WriteFile(docker, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
}

// edgeCreates lists the positions among all docker calls of the
// `network create` calls of the network.
func edgeCreates(calls []string, network string) []int {
	var out []int
	for i, call := range calls {
		if strings.HasPrefix(call, "network create ") && strings.HasSuffix(call, " "+network) {
			out = append(out, i)
		}
	}
	return out
}

func firstStackDeploy(calls []string) int {
	return slices.IndexFunc(calls, func(c string) bool { return strings.HasPrefix(c, "stack deploy ") })
}

// A missing edge network is made once, as an overlay network labelled as the
// main stack's and not attachable, before any stack is deployed: on a first
// deploy and over a site that has no edge network yet. The stacks are
// deployed with its range as EDGE_SUBNET.
func TestDeployMakesTheMissingEdgeNetworkBeforeAnyStack(t *testing.T) {
	t.Parallel()
	const subnet = "10.77.3.0/24"
	const environment = "local"
	for _, siteUp := range []bool{false, true} {
		name := environment + ", first deploy"
		if siteUp {
			name = environment + ", over a site without it"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			recordEdgeSubnet(t, st)
			stack, edge := "nommie-"+environment, edgeOf(environment)
			st.eng.set("DOCKER_NETWORK_UP", "none")
			st.eng.set("DOCKER_NETWORK_RANGES", subnet)
			if siteUp {
				st.eng.addNetwork(stack+"_default", stack)
			}
			res := st.deployRun(environment)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}

			calls := st.eng.calls("")
			creates := edgeCreates(calls, edge)
			if len(creates) != 1 {
				t.Fatalf("%s was made %d times; want once: %v", edge, len(creates), st.eng.calls("network create"))
			}
			create := calls[creates[0]]
			fields := strings.Fields(create)
			if !slices.Contains(fields, "overlay") && !slices.Contains(fields, "--driver=overlay") {
				t.Errorf("made as %q; want an overlay network", create)
			}
			label := "com.docker.stack.namespace=" + stack
			if !strings.Contains(create, "--label "+label+" ") && !strings.Contains(create, "--label="+label+" ") {
				t.Errorf("made as %q; want the label %s", create, label)
			}
			if strings.Contains(create, "--attachable") {
				t.Errorf("made as %q; want it not attachable", create)
			}
			if first := firstStackDeploy(calls); first < creates[0] {
				t.Errorf("a stack was deployed at call %d, before %s was made at %d", first, edge, creates[0])
			}
			// The stacks are rendered before anything changes, the edge
			// network's making included.
			if rendered := indexOfCall(calls, "stack config", ""); rendered < 0 || rendered > creates[0] {
				t.Errorf("first rendering at call %d, network made at %d; want the rendering first", rendered, creates[0])
			}

			body, err := os.ReadFile(filepath.Join(st.eng.state, "edge-deploys"))
			if err != nil {
				t.Fatal(err)
			}
			main := 0
			for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
				if !strings.Contains(line, " stack.yaml ") {
					continue
				}
				main++
				if got, _, _ := strings.Cut(line, " "); got != subnet {
					t.Errorf("main stack deployed with EDGE_SUBNET %s; want %s: %s", got, subnet, line)
				}
			}
			if main == 0 {
				t.Error("the main stack was never deployed")
			}
		})
	}
}

// Criterion 15: no file of the site's stacks or of Caddy names Grafana,
// comments aside, so none names a network for it or serves it.
func TestTheSitesFilesNameNoGrafana(t *testing.T) {
	t.Parallel()
	for _, file := range []string{
		"Caddyfile", "postgres.yaml", "stack.yaml", "stack.local.yaml", "stack.public.yaml",
		"migrate.yaml", "migrate.local.yaml", "publish.yaml",
	} {
		body, err := os.ReadFile(filepath.Join("..", "..", "deploy", file))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(body), "\n") {
			text, _, _ := strings.Cut(strings.TrimSpace(line), "#")
			if strings.Contains(strings.ToLower(text), "grafana") {
				t.Errorf("deploy/%s:%d names Grafana: %q", file, i+1, line)
			}
		}
	}
}
