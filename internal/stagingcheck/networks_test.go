//go:build staging

package stagingcheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// This test reads which networks the site's services are on and how the
// networks are set. That Docker keeps networks apart is taken as given, and
// that a back end believes a forwarding header only from the range it is
// given is tested in internal/ratelimit and internal/api.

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
	if !describeNetwork(t, publishNetwork).Internal {
		t.Errorf("%s is not internal", publishNetwork)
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
// end trusts only the range of the network it shares with Caddy, and no
// network of the site is attachable.
func TestSiteNetworksKeepServicesApart(t *testing.T) {
	requireTwoBackends(t)

	t.Run("each container is on its service's networks alone", requireEachOnItsNetworks)
	t.Run("no network is attachable", requireNoNetworkAttachable)
	t.Run("the backends trust the edge network's range", requireBackendsTrustTheEdgeRange)
}
