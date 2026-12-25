package deployscripts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// siteNetworks are the networks of an environment that a take-down removes,
// each with the stack it belongs to.
func siteNetworks(environment string) []struct{ name, stack string } {
	stack := "nommie-" + environment
	return []struct{ name, stack string }{
		{stack + "_default", stack},
		{stack + "_edge", stack},
		{stack + "_poller", stack},
		{stack + "-publish_default", stack + "-publish"},
	}
}

// down does not end while any one of the site's networks is left, and
// succeeds once it is gone.
func TestDownWaitsForEachOfTheSiteNetworks(t *testing.T) {
	t.Parallel()
	const environment = "check"
	for _, network := range siteNetworks(environment) {
		t.Run(network.name, func(t *testing.T) {
			t.Parallel()
			st := downStage(t)
			for _, name := range threeStacks(environment) {
				st.eng.addStack(name)
			}
			st.eng.addNetwork(network.name, network.stack)
			st.eng.set("DOCKER_NETWORK_STUCK", network.name)
			b := st.startCommand(t, st.root, filepath.Join(st.deploy, "scripts", "down"), environment)
			b.waitUntil(t, "the second look at "+network.name, st.networkAsked(network.name))
			if !b.running() {
				t.Fatalf("down ended while %s was there\n%s", network.name, b.out.String())
			}
			// The network goes at last.
			if err := os.Remove(filepath.Join(st.eng.state, "networks", network.name)); err != nil {
				t.Fatal(err)
			}
			if code := b.wait(t); code != 0 {
				t.Errorf("exit %d once %s was gone; want 0\n%s", code, network.name, b.out.String())
			}
			st.wantNoLock(t, environment)
		})
	}
}

// An edge network left with no stack to remove it, all that is left of the
// site, is removed, and down succeeds.
func TestDownRemovesAnEdgeNetworkLeftAlone(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := downStage(t)
			edge := edgeOf(environment)
			st.eng.addNetwork(edge, "nommie-"+environment)
			res := st.down(nil, environment)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if st.eng.networkKept(edge) {
				t.Errorf("%s is left", edge)
			}
			st.wantNoLock(t, environment)
		})
	}
}

// down leaves the network shared with Grafana while the site's own go.
func TestDownLeavesGrafanasNetwork(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := downStage(t)
			for _, name := range threeStacks(environment) {
				st.eng.addStack(name)
			}
			for _, network := range siteNetworks(environment) {
				st.eng.addNetwork(network.name, network.stack)
			}
			grafana := "nommie-" + environment + "-grafana"
			st.eng.addNetwork(grafana, "")
			res := st.down(nil, environment)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			for _, network := range siteNetworks(environment) {
				if st.eng.networkKept(network.name) {
					t.Errorf("%s is left", network.name)
				}
			}
			if !st.eng.networkKept(grafana) {
				t.Errorf("%s was removed", grafana)
			}
		})
	}
}

// A network that is not gone within the limit fails the take-down, which names
// it.
func TestDownFailsNamingANetworkThatStays(t *testing.T) {
	t.Parallel()
	st := downStage(t)
	const network = "nommie-check_poller"
	for _, name := range threeStacks("check") {
		st.eng.addStack(name)
	}
	st.eng.addNetwork(network, "nommie-check")
	st.eng.set("DOCKER_NETWORK_STUCK", network)
	res := st.down([]string{"DOWN_TIMEOUT=2"}, "check")
	if res.code != 1 {
		t.Fatalf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if !strings.Contains(res.stderr, network) {
		t.Errorf("down said %q; want it to name %s", res.stderr, network)
	}
	st.wantNoLock(t, "check")
}

// A limit that is not a whole number above 0 is a usage error, and nothing is
// removed.
func TestDownRefusesALimitThatIsNoNumberOfSeconds(t *testing.T) {
	t.Parallel()
	for _, limit := range []string{"0", "-1", "1.5", "soon"} {
		t.Run(limit, func(t *testing.T) {
			t.Parallel()
			st := downStage(t)
			st.eng.addStack("nommie-check")
			res := st.down([]string{"DOWN_TIMEOUT=" + limit}, "check")
			if res.code != 2 || !strings.Contains(res.stderr, "DOWN_TIMEOUT") {
				t.Errorf("exit %d, stderr %q; want 2, naming DOWN_TIMEOUT", res.code, res.stderr)
			}
			if removed := st.removedStacks(); len(removed) != 0 {
				t.Errorf("stacks removed %v; want none", removed)
			}
		})
	}
}
