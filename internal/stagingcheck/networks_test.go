//go:build staging

package stagingcheck

import (
	"slices"
	"strings"
	"testing"
)

// scripts/check-environments checks which networks each service is on. These
// tests read what only a running stack shows. That a back end believes a
// forwarding header only from the range it is given is tested in
// internal/ratelimit and internal/api.

const (
	siteStack      = "nommie-local"
	fakeIDPService = siteStack + "_fakeidp"
	pollerService  = siteStack + "_poller"
)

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

// Caddy, on the edge network, is the control: a way out is seen where there is
// one.
func TestPostgresHasNoWayOut(t *testing.T) {
	if hasDefaultRoute(t, runningContainer(t, postgresService)) {
		t.Error("Postgres has a default route")
	}
	if !hasDefaultRoute(t, runningContainer(t, caddyService)) {
		t.Error("Caddy has no default route")
	}
}

func TestBackendsTrustTheEdgeNetworksRangeAlone(t *testing.T) {
	ranges := strings.Fields(mustDocker(t, "network", "inspect", siteStack+"_edge",
		"--format", "{{range .IPAM.Config}}{{println .Subnet}}{{end}}"))
	if len(ranges) != 1 {
		t.Fatalf("the edge network has the ranges %v, want one", ranges)
	}
	for _, id := range hardenedContainers(t, backendService, false) {
		env := strings.Split(mustDocker(t, "inspect", "--format", "{{range .Config.Env}}{{println .}}{{end}}", id), "\n")
		if want := "TRUSTED_PROXIES=" + ranges[0]; !slices.Contains(env, want) {
			t.Errorf("a backend's environment lacks %s:\n%s", want, strings.Join(env, "\n"))
		}
	}
}
