//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
	"slices"
	"testing"
)

// inspectService runs `docker inspect` of a monitoring service's container.
func inspectService(t *testing.T, service string) containerInspect {
	t.Helper()
	return inspectContainer(t, monContainer(t, service))
}

// portBindings lists a container's published ports as
// "port address:hostport", sorted. The format selects the map of bindings.
func portBindings(t *testing.T, id, format string) []string {
	t.Helper()
	out := inspectFormat(t, id, format)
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
	slices.Sort(all)
	return all
}

func TestMonitoringPublishesGrafanaOnLoopbackAlone(t *testing.T) {
	monUp(t)
	if all := composeContainers(t, monProject, "", true); len(all) != len(monServices) {
		t.Fatalf("the project has the containers %v, want %d", all, len(monServices))
	}
	for _, service := range monServices {
		var want []string
		if service == monGrafana {
			want = []string{"3000/tcp 127.0.0.1:3000"}
		}
		for _, format := range []string{"{{json .HostConfig.PortBindings}}", "{{json .NetworkSettings.Ports}}"} {
			if got := portBindings(t, monContainer(t, service), format); !slices.Equal(got, want) {
				t.Errorf("%s publishes %v (%s), want %v", service, got, format, want)
			}
		}
	}
	requireGrafanaHealthy(t)
}

func TestMonitoringContainersAreConfined(t *testing.T) {
	monUp(t)
	for _, s := range []struct {
		service string
		root    bool
		memory  int64
		pids    int64
		binds   []string
	}{
		{service: monLoki, memory: 512 << 20, pids: 200},
		{service: monAlloy, root: true, memory: 256 << 20, pids: 200, binds: []string{dockerSocket}},
		{service: monPrometheus, memory: 256 << 20, pids: 200},
		{service: monGrafana, memory: 512 << 20, pids: 500},
	} {
		t.Run(s.service, func(t *testing.T) {
			c := inspectService(t, s.service)
			switch {
			case !s.root && runsAsRoot(c.Config.User):
				t.Errorf("runs as user %q, want one that is not root", c.Config.User)
			// An empty user is the image's default, which a new version may
			// change.
			case s.root && (c.Config.User == "" || !runsAsRoot(c.Config.User)):
				t.Errorf("runs as user %q, want root, named in the file", c.Config.User)
			}
			if !slices.Contains(c.HostConfig.CapDrop, "ALL") {
				t.Errorf("dropped capabilities are %v, want ALL", c.HostConfig.CapDrop)
			}
			if len(c.HostConfig.CapAdd) != 0 {
				t.Errorf("added capabilities are %v, want none", c.HostConfig.CapAdd)
			}
			if c.HostConfig.Memory != s.memory {
				t.Errorf("the memory limit is %d bytes, want %d", c.HostConfig.Memory, s.memory)
			}
			if c.HostConfig.PidsLimit != s.pids {
				t.Errorf("the limit on processes is %d, want %d", c.HostConfig.PidsLimit, s.pids)
			}
			log := c.HostConfig.LogConfig
			if log.Type != "json-file" || log.Config["max-size"] != "10m" || log.Config["max-file"] != "3" {
				t.Errorf("the log is %s %v, want json-file with max-size 10m and max-file 3", log.Type, log.Config)
			}
			var binds []string
			for _, m := range c.Mounts {
				if m.Type == "bind" {
					binds = append(binds, m.Destination)
				}
			}
			if !slices.Equal(binds, s.binds) {
				t.Errorf("the bind mounts are %v, want %v", binds, s.binds)
			}
		})
	}
}

func TestMonitoringContainersRestartUnlessStopped(t *testing.T) {
	monUp(t)
	for _, service := range monServices {
		if got := inspectFormat(t, monContainer(t, service), "{{.HostConfig.RestartPolicy.Name}}"); got != "unless-stopped" {
			t.Errorf("the restart policy of %s is %q, want unless-stopped", service, got)
		}
	}
}
