package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests run the real deploy/scripts/deploy against the stand-in for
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
	for _, environment := range environments {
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
}

// When the edge network exists, a deploy makes none.
func TestDeployMakesNoEdgeNetworkWhenThereIsOne(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, siteUp := range []bool{false, true} {
			name := environment + ", left with no stack"
			if siteUp {
				name = environment + ", over a running site"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				st := deployStage(t, environment)
				edge := edgeOf(environment)
				if !siteUp {
					st.eng.set("DOCKER_NETWORK_UP", "none")
					st.eng.addNetwork(edge, "nommie-"+environment)
				}
				if res := st.deployRun(environment); res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if made := edgeCreates(st.eng.calls(""), edge); len(made) != 0 {
					t.Errorf("%s was made although it existed: %v", edge, st.eng.calls("network create"))
				}
			})
		}
	}
}

// No deploy makes a network for Grafana, with no network there at all, nor
// does it run anything of Compose's, which is how monitoring is run.
func TestDeployMakesNoNetworkForGrafana(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, siteUp := range []bool{false, true} {
			name := environment + ", first deploy"
			if siteUp {
				name = environment + ", over a running site"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				st := deployStage(t, environment)
				stack := "nommie-" + environment
				st.eng.set("DOCKER_NETWORK_UP", "none")
				if siteUp {
					st.eng.addNetwork(stack+"_default", stack)
					st.eng.addNetwork(edgeOf(environment), stack)
				}
				if res := st.deployRun(environment); res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				for _, call := range st.eng.calls("network ") {
					if strings.Contains(call, "grafana") {
						t.Errorf("the deploy ran %q", call)
					}
				}
				if calls := st.eng.calls("compose "); len(calls) != 0 {
					t.Errorf("the deploy ran %v", calls)
				}
			})
		}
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

// A deploy whose edge network cannot be made stops with no stack deployed.
func TestDeployStopsWhenTheEdgeNetworkCannotBeMade(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, siteUp := range []bool{false, true} {
			name := environment + ", first deploy"
			if siteUp {
				name = environment + ", over a site without it"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				st := deployStage(t, environment)
				stack := "nommie-" + environment
				st.eng.set("DOCKER_NETWORK_UP", "none")
				if siteUp {
					st.eng.addNetwork(stack+"_default", stack)
				}
				st.eng.set("DOCKER_FAIL", "network:create")
				res := st.deployRun(environment)
				if res.code == 0 {
					t.Errorf("exit 0; want a failure, stderr %q", res.stderr)
				}
				if made := edgeCreates(st.eng.calls(""), edgeOf(environment)); len(made) == 0 {
					t.Errorf("%s was never asked for: %v", edgeOf(environment), st.eng.calls("network"))
				}
				if got := st.stacksDeployed(); len(got) != 0 {
					t.Errorf("stacks deployed %v; want none", got)
				}
			})
		}
	}
}

func requireRefusedOverRanges(t *testing.T, st *stage, environment string, res result) {
	t.Helper()
	if res.code == 0 {
		t.Errorf("exit 0; want a failure, stderr %q", res.stderr)
	}
	if !strings.Contains(res.stderr, edgeOf(environment)) {
		t.Errorf("stderr %q does not name %s", res.stderr, edgeOf(environment))
	}
	if got := st.stacksDeployed(); len(got) != 0 {
		t.Errorf("stacks deployed %v; want none", got)
	}
}

// A deploy whose edge network has more than one range stops before any stack,
// naming the network.
func TestDeployRefusesAnEdgeNetworkWithSeveralRanges(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, ranges, up string
	}{
		{"two ranges on a network there already", "10.0.5.0/24 10.0.6.0/24", "1"},
		{"two ranges on a network just made", "10.0.5.0/24 10.0.6.0/24", "none"},
		{"an IPv4 and an IPv6 range", "10.0.5.0/24 fd00:5::/64", "1"},
	}
	for _, environment := range environments {
		for _, c := range cases {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				t.Parallel()
				st := deployStage(t, environment)
				st.eng.set("DOCKER_NETWORK_UP", c.up)
				st.eng.set("DOCKER_NETWORK_RANGES", c.ranges)
				requireRefusedOverRanges(t, st, environment, st.deployRun(environment))
			})
		}
	}
}
