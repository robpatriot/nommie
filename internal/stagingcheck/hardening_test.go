//go:build staging

package stagingcheck

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests read the containers of the site's own services, as local staging
// runs them.

const hardenedPids = 200

var hardenedServices = []struct {
	name, service string
	job           bool
	memory        int64
	capAdd        []string
	// writable are the destinations of the mounts the container may write to,
	// each with the kind of its mount.
	writable map[string]string
}{
	{name: "backend", service: backendService, memory: 512 << 20},
	{
		name: "postgres", service: postgresService, memory: 1 << 30,
		writable: map[string]string{"/var/lib/postgresql": "volume", "/var/run/postgresql": "tmpfs"},
	},
	{
		name: "caddy", service: caddyService, memory: 512 << 20, capAdd: []string{"NET_BIND_SERVICE"},
		writable: map[string]string{"/data": "volume", "/etc/caddy": "volume"},
	},
	{name: "migrate", service: migrateService, job: true, memory: 256 << 20},
	{name: "publish", service: publishService, job: true, memory: 128 << 20, writable: map[string]string{"/site": "volume"}},
}

// hardenedContainers are the running containers of a service, or for a job the
// container of its last run.
func hardenedContainers(t *testing.T, service string, job bool) []string {
	t.Helper()
	if job {
		// docker ps lists the newest first.
		return containersOf(t, service)[:1]
	}
	runningContainer(t, service)
	return strings.Fields(mustDocker(t, "ps", "-q", "--no-trunc", "--filter", "status=running",
		"--filter", "label=com.docker.swarm.service.name="+service))
}

// eachHardened runs check on every container of every one of the site's
// services, as a subtest of each service.
func eachHardened(t *testing.T, check func(t *testing.T, i int, id string, c containerInspect)) {
	t.Helper()
	for i, s := range hardenedServices {
		t.Run(s.name, func(t *testing.T) {
			for _, id := range hardenedContainers(t, s.service, s.job) {
				check(t, i, id, inspectContainer(t, id))
			}
		})
	}
}

func TestSiteServicesAreReadOnlyWithNoCapabilityButThoseNeeded(t *testing.T) {
	eachHardened(t, func(t *testing.T, i int, _ string, c containerInspect) {
		if !c.HostConfig.ReadonlyRootfs {
			t.Error("the root filesystem is not read-only")
		}
		if !slices.Contains(c.HostConfig.CapDrop, "ALL") {
			t.Errorf("dropped capabilities are %v, want ALL", c.HostConfig.CapDrop)
		}
		var added []string
		for _, name := range c.HostConfig.CapAdd {
			added = append(added, strings.TrimPrefix(name, "CAP_"))
		}
		if !slices.Equal(added, hardenedServices[i].capAdd) {
			t.Errorf("added capabilities are %v, want %v", added, hardenedServices[i].capAdd)
		}
	})
}

func TestSiteServicesDoNotRunAsRoot(t *testing.T) {
	eachHardened(t, func(t *testing.T, i int, _ string, c containerInspect) {
		if runsAsRoot(c.Config.User) {
			t.Errorf("runs as user %q, want one that is not root", c.Config.User)
		}
		if hardenedServices[i].name == "postgres" && c.Config.User != "postgres" {
			t.Errorf("Postgres's configured user is %q, want postgres", c.Config.User)
		}
	})
}

func TestSiteServicesHaveMemoryAndProcessLimits(t *testing.T) {
	eachHardened(t, func(t *testing.T, i int, _ string, c containerInspect) {
		if want := hardenedServices[i].memory; c.HostConfig.Memory != want {
			t.Errorf("the memory limit is %d bytes, want %d", c.HostConfig.Memory, want)
		}
		if c.HostConfig.PidsLimit != hardenedPids {
			t.Errorf("the limit on processes is %d, want %d", c.HostConfig.PidsLimit, hardenedPids)
		}
	})
}

// writableMounts is every mount the container may write to, by destination,
// with its kind.
func writableMounts(t *testing.T, id string, c containerInspect) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, m := range c.Mounts {
		if m.RW {
			got[m.Destination] = m.Type
		}
	}
	// A tmpfs need not be among the mounts above.
	var inspected []struct {
		HostConfig struct {
			Tmpfs  map[string]string
			Mounts []struct {
				Type     string
				Target   string
				ReadOnly bool
			}
		}
	}
	if err := json.Unmarshal([]byte(mustDocker(t, "inspect", id)), &inspected); err != nil || len(inspected) != 1 {
		t.Fatalf("decoding docker inspect of %s: %v", id, err)
	}
	for destination := range inspected[0].HostConfig.Tmpfs {
		got[destination] = "tmpfs"
	}
	for _, m := range inspected[0].HostConfig.Mounts {
		if m.Type == "tmpfs" && !m.ReadOnly {
			got[m.Target] = "tmpfs"
		}
	}
	return got
}

func TestSiteServicesWriteOnlyWhereTheyMust(t *testing.T) {
	eachHardened(t, func(t *testing.T, i int, id string, c containerInspect) {
		if got, want := writableMounts(t, id, c), hardenedServices[i].writable; !maps.Equal(got, want) {
			t.Errorf("writable mounts are %v, want %v", got, want)
		}
		if hardenedServices[i].name != "caddy" {
			return
		}
		served := false
		for _, m := range c.Mounts {
			if m.Destination == "/srv" {
				served = true
				if m.RW {
					t.Error("/srv is writable, want it read-only")
				}
			}
		}
		if !served {
			t.Error("Caddy has no mount at /srv")
		}
	})
}

// A run of the staging check sets local staging up afresh, on which Caddy
// never tries to write its configuration, or its own authority's certificate,
// where it cannot.
func TestCaddyDoesNotFailToWriteWhatItNeedNot(t *testing.T) {
	log := serviceLogs(caddyService, true)
	if strings.TrimSpace(log) == "" {
		t.Fatal("Caddy has no log to read")
	}
	for _, line := range strings.Split(log, "\n") {
		for _, message := range []string{"unable to autosave config", "failed to install root certificate"} {
			if strings.Contains(line, message) {
				t.Errorf("Caddy's log holds: %s", line)
			}
		}
	}
}

// addVariable adds a variable to the environment of a service in a stack file.
func addVariable(t *testing.T, file, service, variable string) {
	t.Helper()
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	before, after, ok := strings.Cut(string(body), "\n  "+service+":\n")
	if !ok {
		t.Fatalf("%s has no service %s", file, service)
	}
	const environment = "\n    environment:\n"
	if !strings.Contains(after, environment) {
		t.Fatalf("%s gives %s no environment to add to", file, service)
	}
	after = strings.Replace(after, environment, environment+"      "+variable+": \"1\"\n", 1)
	if err := os.WriteFile(file, []byte(before+"\n  "+service+":\n"+after), 0o644); err != nil {
		t.Fatal(err)
	}
}

// wantedTasks are the tasks of a service that Swarm means to run.
func wantedTasks(t *testing.T, service string) []string {
	t.Helper()
	return strings.Fields(mustDocker(t, "service", "ps", "-q", "--no-trunc", "--filter", "desired-state=running", service))
}

// A deploy that changes the definitions of Postgres and the back end together
// succeeds and rolls back neither, and the Postgres it replaces shuts down
// cleanly.
func TestDeployChangingPostgresAndBackendRollsBackNeither(t *testing.T) {
	requireTwoBackends(t)
	unchanged := false
	restoreAfter(t, &unchanged)

	suffix, err := randomHex(4)
	if err != nil {
		t.Fatal(err)
	}
	variable := "HARDENING_CHECK_" + suffix
	folder := t.TempDir()
	copyDir(t, filepath.Join(repoRoot(t), "deploy"), folder)
	addVariable(t, filepath.Join(folder, "postgres.yaml"), "postgres", variable)
	addVariable(t, filepath.Join(folder, "stack.yaml"), "backend", variable)

	services := []string{postgresService, backendService}
	before := map[string][]string{}
	for _, service := range services {
		before[service] = wantedTasks(t, service)
	}
	old := runningContainer(t, postgresService)

	if out, _, err := deployFrom(t, folder, 6*time.Minute); err != nil {
		t.Fatalf("deploy changing Postgres and the back end: %v\n%s", err, out)
	}

	for _, service := range services {
		after := wantedTasks(t, service)
		if len(after) != len(before[service]) {
			t.Errorf("%s wants %d tasks, had %d", service, len(after), len(before[service]))
		}
		for _, task := range after {
			if slices.Contains(before[service], task) {
				t.Errorf("task %s of %s was not replaced", task, service)
			}
		}
		state := strings.TrimSpace(mustDocker(t, "service", "inspect", "--format",
			"{{with .UpdateStatus}}{{.State}}{{end}}", service))
		// The main stack's deploy follows Postgres's own and, finding nothing
		// to change in it, clears its state.
		if state != "completed" && (service != postgresService || state != "") {
			t.Errorf("the update of %s is %q, want completed", service, state)
		}
		env := mustDocker(t, "service", "inspect", "--format", "{{json .Spec.TaskTemplate.ContainerSpec.Env}}", service)
		if !strings.Contains(env, variable) {
			t.Errorf("%s does not run the new definition: its environment is %s", service, env)
		}
	}
	requireTwoBackends(t)

	ended := strings.TrimSpace(mustDocker(t, "inspect", "--format", "{{.State.Status}} {{.State.ExitCode}}", old))
	if ended != "exited 0" {
		t.Errorf("the replaced Postgres container is %q, want exited 0", ended)
	}
	log := mustDocker(t, "logs", old)
	// A new volume's set-up shuts a temporary server down too, so the line
	// must follow the last start.
	shut := strings.LastIndex(log, "database system is shut down")
	if shut < 0 || shut < strings.LastIndex(log, "database system is ready to accept connections") {
		t.Errorf("the replaced Postgres container's log does not end in a shutdown:\n%s", log)
	}
}
