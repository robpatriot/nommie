//go:build staging

package stagingcheck

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const pollerMemory = 128 << 20

// After the deploy of local staging the poller exists and wants no replica.
func TestLocalPollerServiceIsIdle(t *testing.T) {
	if got := replicas(t, pollerService); got != "0/0" {
		t.Errorf("%s replicas = %s, want 0/0", pollerService, got)
	}
}

// pollerContainerSpec is what Swarm holds of the containers the poller would
// run. It has none, so its definition is all there is to read.
type pollerContainerSpec struct {
	ContainerSpec struct {
		Image          string
		ReadOnly       bool
		CapabilityDrop []string
		CapabilityAdd  []string
		Mounts         []struct {
			Type   string
			Target string
		}
	}
	Resources struct {
		Limits struct {
			MemoryBytes int64
			Pids        int64
		}
	}
}

func inspectPoller(t *testing.T) pollerContainerSpec {
	t.Helper()
	out := mustDocker(t, "service", "inspect", "--format", "{{json .Spec.TaskTemplate}}", pollerService)
	var spec pollerContainerSpec
	if err := json.Unmarshal([]byte(out), &spec); err != nil {
		t.Fatalf("decoding the definition of %s: %v\n%s", pollerService, err, out)
	}
	return spec
}

// `docker stack deploy` silently ignores what it does not support, so the
// limits are read from the service and not from the stack file.
func TestLocalPollerServiceIsHardened(t *testing.T) {
	spec := inspectPoller(t)
	c, limits := spec.ContainerSpec, spec.Resources.Limits
	if !c.ReadOnly {
		t.Error("the root filesystem is not read-only")
	}
	if !slices.Equal(c.CapabilityDrop, []string{"ALL"}) {
		t.Errorf("dropped capabilities are %v, want ALL", c.CapabilityDrop)
	}
	if len(c.CapabilityAdd) != 0 {
		t.Errorf("added capabilities are %v, want none", c.CapabilityAdd)
	}
	if limits.MemoryBytes != pollerMemory {
		t.Errorf("the memory limit is %d bytes, want %d", limits.MemoryBytes, pollerMemory)
	}
	if limits.Pids != hardenedPids {
		t.Errorf("the limit on processes is %d, want %d", limits.Pids, hardenedPids)
	}
	// Each mount's kind by its target. The socket's source is left out: Docker
	// Desktop holds a path of its own for it.
	got := map[string]string{}
	for _, m := range c.Mounts {
		got[m.Target] = m.Type
	}
	want := map[string]string{dockerSocket: "bind", "/tmp": "tmpfs"}
	if len(c.Mounts) != len(want) || !maps.Equal(got, want) {
		t.Errorf("mounts are %+v, want %v", c.Mounts, want)
	}
}

// One look of the poller, at an environment that does not exist, so that it
// starts nothing and asks no registry. It shows that the script starts, writes
// its folder and reaches Docker within the limits, and nothing of what a look
// does after that.
func TestPollerLooksWithinItsLimits(t *testing.T) {
	image := inspectPoller(t).ContainerSpec.Image
	suffix, err := randomHex(6)
	if err != nil {
		t.Fatal(err)
	}
	environment := "absent-" + suffix

	out, err := docker(2*time.Minute, "run", "--rm",
		"--read-only", "--cap-drop", "ALL", "--tmpfs", "/tmp",
		"--memory", strconv.Itoa(pollerMemory), "--pids-limit", strconv.Itoa(hardenedPids),
		"-v", dockerSocket+":"+dockerSocket, "-e", "ACCEPTS=candidates",
		image, "poll", environment, "--once")
	if err != nil {
		t.Fatalf("poll %s --once: %v\n%s", environment, err, out)
	}
	if !strings.Contains(out, "not deployed") || !strings.Contains(out, environment) {
		t.Errorf("poll %s --once did not log that it is not deployed:\n%s", environment, out)
	}
}
