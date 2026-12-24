//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

type monInspect struct {
	Config struct {
		User string
	}
	HostConfig struct {
		ReadonlyRootfs bool
		CapDrop        []string
		PortBindings   map[string]json.RawMessage
		Memory         int64
		LogConfig      struct {
			Type   string
			Config map[string]string
		}
	}
	Mounts []struct {
		Type        string
		Destination string
	}
	NetworkSettings struct {
		Ports    map[string][]struct{ HostPort string }
		Networks map[string]json.RawMessage
	}
}

// inspectService runs `docker inspect` of a monitoring service's container.
func inspectService(t *testing.T, service string) monInspect {
	t.Helper()
	out := mustDocker(t, "inspect", monContainer(t, service))
	var all []monInspect
	if err := json.Unmarshal([]byte(out), &all); err != nil || len(all) != 1 {
		t.Fatalf("decoding docker inspect of %s: %v\n%s", service, err, out)
	}
	return all[0]
}

func runsAsRoot(user string) bool {
	name, _, _ := strings.Cut(user, ":")
	return name == "" || name == "0" || name == "root"
}

// Criterion 16.
func TestMonitoringLokiIsHardened(t *testing.T) {
	monUp(t)
	c := inspectService(t, monLoki)
	if runsAsRoot(c.Config.User) {
		t.Errorf("Loki runs as user %q, want one that is not root", c.Config.User)
	}
	if !c.HostConfig.ReadonlyRootfs {
		t.Error("Loki's root filesystem is not read-only")
	}
	if !slices.Contains(c.HostConfig.CapDrop, "ALL") {
		t.Errorf("Loki's dropped capabilities are %v, want ALL", c.HostConfig.CapDrop)
	}
}

// Criterion 17.
func TestMonitoringAlloyIsHardened(t *testing.T) {
	monUp(t)
	c := inspectService(t, monAlloy)
	// An empty user is the image's default, which a new version may change.
	if c.Config.User == "" || !runsAsRoot(c.Config.User) {
		t.Errorf("Alloy runs as user %q, want root, named in the stack file", c.Config.User)
	}
	if !c.HostConfig.ReadonlyRootfs {
		t.Error("Alloy's root filesystem is not read-only")
	}
	if !slices.Contains(c.HostConfig.CapDrop, "ALL") {
		t.Errorf("Alloy's dropped capabilities are %v, want ALL", c.HostConfig.CapDrop)
	}
	var binds []string
	for _, m := range c.Mounts {
		t.Logf("mount: type %s destination %s", m.Type, m.Destination)
		if m.Type == "bind" {
			binds = append(binds, m.Destination)
		}
	}
	if !slices.Equal(binds, []string{"/var/run/docker.sock"}) {
		t.Errorf("Alloy's bind mounts are %v, want only /var/run/docker.sock", binds)
	}
}

func TestMonitoringGrafanaIsHardened(t *testing.T) {
	monUp(t)
	c := inspectService(t, monGrafana)
	if runsAsRoot(c.Config.User) {
		t.Errorf("Grafana runs as user %q, want one that is not root", c.Config.User)
	}
	if !c.HostConfig.ReadonlyRootfs {
		t.Error("Grafana's root filesystem is not read-only")
	}
	if !slices.Contains(c.HostConfig.CapDrop, "ALL") {
		t.Errorf("Grafana's dropped capabilities are %v, want ALL", c.HostConfig.CapDrop)
	}
	for _, m := range c.Mounts {
		if m.Type == "bind" {
			t.Errorf("Grafana has a bind mount at %s", m.Destination)
		}
	}
}

func TestMonitoringPublishesNoPort(t *testing.T) {
	monUp(t)
	for _, service := range []string{monLoki, monAlloy, monGrafana} {
		ports := strings.TrimSpace(mustDocker(t, "service", "inspect", "--format", "{{json .Endpoint.Ports}}", service))
		if ports != "null" && ports != "[]" {
			t.Errorf("service %s publishes ports: %s", service, ports)
		}
		c := inspectService(t, service)
		if len(c.HostConfig.PortBindings) != 0 {
			t.Errorf("%s has port bindings: %v", service, c.HostConfig.PortBindings)
		}
		for port, bindings := range c.NetworkSettings.Ports {
			if len(bindings) != 0 {
				t.Errorf("%s publishes %s: %v", service, port, bindings)
			}
		}
	}
}

// Criterion 19.
func TestMonitoringHasMemoryLimitsAndBoundedLogs(t *testing.T) {
	monUp(t)
	for _, service := range []string{monLoki, monAlloy, monGrafana} {
		limit := strings.TrimSpace(mustDocker(t, "service", "inspect", "--format",
			"{{.Spec.TaskTemplate.Resources.Limits.MemoryBytes}}", service))
		if limit == "" || limit == "0" || limit == "<no value>" {
			t.Errorf("service %s has no memory limit (%q)", service, limit)
		}
		c := inspectService(t, service)
		if c.HostConfig.Memory <= 0 {
			t.Errorf("the container of %s has no memory limit", service)
		}
		log := c.HostConfig.LogConfig
		if log.Type != "json-file" || log.Config["max-size"] != "10m" || log.Config["max-file"] != "3" {
			t.Errorf("the log of %s is %s %v, want json-file with max-size 10m and max-file 3", service, log.Type, log.Config)
		}
	}
}
