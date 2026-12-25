//go:build staging

package stagingcheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// This test reads which networks the site's services are on and how the
// networks are set. That Docker keeps networks apart is taken as given, but
// for one effect that is cheap to read: that Postgres has no way out. That a
// back end believes a forwarding header only from the range it is given is
// tested in internal/ratelimit and internal/api.

const (
	siteStack      = "nommie-local"
	dataNetwork    = siteStack + "_default"
	edgeNetwork    = siteStack + "_edge"
	pollerNetwork  = siteStack + "_poller"
	publishNetwork = siteStack + "-publish_default"
	grafanaShared  = siteStack + "-grafana"
	gatewayBridge  = "docker_gwbridge"
	fakeIDPService = siteStack + "_fakeidp"
	pollerService  = siteStack + "_poller"
)

// networkDescription is what `docker network inspect` says of a network.
type networkDescription struct {
	ID         string `json:"Id"`
	Attachable bool
	Internal   bool
	IPAM       struct {
		Config []struct{ Subnet string }
	}
}

func describeNetwork(t *testing.T, name string) networkDescription {
	t.Helper()
	out := mustDocker(t, "network", "inspect", name)
	var all []networkDescription
	if err := json.Unmarshal([]byte(out), &all); err != nil || len(all) != 1 {
		t.Fatalf("decoding docker network inspect of %s: %v\n%s", name, err, out)
	}
	return all[0]
}

// hasDefaultRoute reads the container's IPv4 routes from the kernel, which
// needs nothing of the image but cat and sends nothing anywhere.
func hasDefaultRoute(t *testing.T, id string) bool {
	t.Helper()
	out := mustDocker(t, "exec", id, "cat", "/proc/net/route")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	// Without the header this is not the table, and no route in it would
	// prove nothing.
	if header := strings.Fields(lines[0]); len(header) < 8 || header[1] != "Destination" || header[7] != "Mask" {
		t.Fatalf("/proc/net/route of container %s is not a route table:\n%s", id, out)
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

// backendContainers are the running containers of the two backends.
func backendContainers(t *testing.T) []string {
	t.Helper()
	ids := hardenedContainers(t, backendService, false)
	if len(ids) != 2 {
		t.Fatalf("running backend containers = %v, want 2", ids)
	}
	return ids
}

// requireNetworks fails unless the container is on exactly the networks,
// Docker's own bridge aside.
func requireNetworks(t *testing.T, what, id string, want ...string) {
	t.Helper()
	var got []string
	for name := range inspectContainer(t, id).NetworkSettings.Networks {
		if name != gatewayBridge {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s is on %v, want exactly %v", what, got, want)
	}
}

func requireEachOnItsNetworks(t *testing.T) {
	for _, s := range []struct {
		service  string
		job      bool
		networks []string
	}{
		{service: postgresService, networks: []string{dataNetwork}},
		{service: backendService, networks: []string{dataNetwork, edgeNetwork}},
		{service: caddyService, networks: []string{edgeNetwork, grafanaShared}},
		{service: fakeIDPService, networks: []string{edgeNetwork, grafanaShared}},
		{service: migrateService, job: true, networks: []string{dataNetwork}},
		{service: publishService, job: true, networks: []string{publishNetwork}},
	} {
		for _, id := range hardenedContainers(t, s.service, s.job) {
			requireNetworks(t, "a container of "+s.service, id, slices.Clone(s.networks)...)
		}
	}

	out := mustDocker(t, "service", "inspect", "--format", "{{json .Spec.TaskTemplate.Networks}}", pollerService)
	var named []struct{ Target string }
	if err := json.Unmarshal([]byte(out), &named); err != nil {
		t.Fatalf("decoding the networks of %s: %v\n%s", pollerService, err, out)
	}
	if want := describeNetwork(t, pollerNetwork).ID; len(named) != 1 || named[0].Target != want {
		t.Errorf("%s names the networks %s, want %s (%s) alone", pollerService, strings.TrimSpace(out), pollerNetwork, want)
	}
}

func requireNoNetworkAttachable(t *testing.T) {
	for _, name := range []string{dataNetwork, edgeNetwork, pollerNetwork, publishNetwork} {
		if describeNetwork(t, name).Attachable {
			t.Errorf("%s is attachable", name)
		}
	}
}

// requireInternalNetworks fails unless the data network and the publish
// step's are internal, and the edge network and the poller's are not.
func requireInternalNetworks(t *testing.T) {
	for _, n := range []struct {
		name     string
		internal bool
	}{
		{dataNetwork, true},
		{publishNetwork, true},
		{edgeNetwork, false},
		{pollerNetwork, false},
	} {
		if got := describeNetwork(t, n.name).Internal; got != n.internal {
			t.Errorf("%s has internal = %t, want %t", n.name, got, n.internal)
		}
	}
}

// requireNoWayOutForPostgres fails if Postgres has a default route. Caddy, on
// the edge network, is the control: a way out is seen where there is one.
func requireNoWayOutForPostgres(t *testing.T) {
	if hasDefaultRoute(t, runningContainer(t, postgresService)) {
		t.Error("Postgres has a default route")
	}
	if !hasDefaultRoute(t, runningContainer(t, caddyService)) {
		t.Error("Caddy has no default route")
	}
}

// requireBackendsTrustTheEdgeRange fails unless each backend's
// TRUSTED_PROXIES is the edge network's one range.
func requireBackendsTrustTheEdgeRange(t *testing.T) {
	config := describeNetwork(t, edgeNetwork).IPAM.Config
	if len(config) != 1 || config[0].Subnet == "" {
		t.Fatalf("%s has the ranges %+v, want one", edgeNetwork, config)
	}
	for _, id := range backendContainers(t) {
		if got := containerVariable(t, id, "TRUSTED_PROXIES"); got != config[0].Subnet {
			t.Errorf("TRUSTED_PROXIES of a backend = %q, want the range of %s, %q", got, edgeNetwork, config[0].Subnet)
		}
	}
}

func containerVariable(t *testing.T, id, variable string) string {
	t.Helper()
	out := mustDocker(t, "inspect", "--format", "{{range .Config.Env}}{{println .}}{{end}}", id)
	for _, line := range strings.Split(out, "\n") {
		if value, ok := strings.CutPrefix(line, variable+"="); ok {
			return value
		}
	}
	t.Fatalf("container %s has no %s", id, variable)
	return ""
}

// The site's services share a network only with those they work with, a back
// end trusts only the range of the network it shares with Caddy, no network of
// the site is attachable, and the data network gives Postgres no way out.
func TestSiteNetworksKeepServicesApart(t *testing.T) {
	requireTwoBackends(t)

	t.Run("each container is on its service's networks alone", requireEachOnItsNetworks)
	t.Run("no network is attachable", requireNoNetworkAttachable)
	t.Run("the data and publish networks alone are internal", requireInternalNetworks)
	t.Run("Postgres has no way out", requireNoWayOutForPostgres)
	t.Run("the backends trust the edge network's range", requireBackendsTrustTheEdgeRange)
}
