//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// publishedPorts lists a container's published ports as
// "port address:hostport".
func publishedPorts(t *testing.T, id string) []string {
	t.Helper()
	out := mustDocker(t, "inspect", "--format", "{{json .NetworkSettings.Ports}}", id)
	var bindings map[string][]struct {
		HostIP   string `json:"HostIp"`
		HostPort string `json:"HostPort"`
	}
	if err := json.Unmarshal([]byte(out), &bindings); err != nil {
		t.Fatalf("decoding the ports of %s: %v\n%s", id, err, out)
	}
	var all []string
	for port, hosts := range bindings {
		for _, h := range hosts {
			all = append(all, port+" "+h.HostIP+":"+h.HostPort)
		}
	}
	return all
}

// What scripts/check-environments cannot read in monitoring.yaml: the user of
// a stock image, and what Docker made of the ports and mounts.
func TestMonitoringContainersAreConfined(t *testing.T) {
	monUp(t)
	for service, id := range monIDs(t) {
		c := inspectContainer(t, id)
		var ports, binds []string
		if service == monGrafana {
			ports = []string{"3000/tcp 127.0.0.1:3000"}
		}
		if service == monAlloy {
			// Root, which the socket needs.
			binds = []string{dockerSocket}
		} else if runsAsRoot(c.Config.User) {
			t.Errorf("%s runs as user %q, want one that is not root", service, c.Config.User)
		}
		if got := publishedPorts(t, id); !slices.Equal(got, ports) {
			t.Errorf("%s publishes %v, want %v", service, got, ports)
		}
		var got []string
		for _, m := range c.Mounts {
			if m.Type == "bind" {
				got = append(got, m.Destination)
			}
		}
		if !slices.Equal(got, binds) {
			t.Errorf("the bind mounts of %s are %v, want %v", service, got, binds)
		}
		if len(c.HostConfig.CapAdd) != 0 {
			t.Errorf("%s has the added capabilities %v, want none", service, c.HostConfig.CapAdd)
		}
	}
}

func TestMonitoringPrometheusCannotReachAlloy(t *testing.T) {
	monUp(t)
	prometheus := monContainer(t, monPrometheus)
	// The control: from there a name resolves and a port that is open answers.
	if out, err := wgetFrom(t, prometheus, "http://loki:3100/ready"); err != nil {
		t.Fatalf("Loki does not answer from Prometheus's namespace: %v\n%s", err, out)
	}
	out, err := wgetFrom(t, prometheus, "http://alloy:12345/-/ready")
	if err == nil || !strings.Contains(out+err.Error(), "refused") {
		t.Errorf("a connection to alloy:12345 was not refused: %v\n%s", err, out)
	}
}
