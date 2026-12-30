package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// wordVariables are the variables of the example that take one of a few words.
var wordVariables = map[string][]string{
	"SITE_DEPLOYS": {"poll", "manual"},
	"SITE_ACCEPTS": {"candidates", "releases"},

	"SITE_DNS_RECORD": {"dynamic", "manual"},
}

// Criterion 33: the example lists both variables, with values that are words.
func TestExampleListsThePollingValues(t *testing.T) {
	t.Parallel()
	variables := exampleVariables(t)
	for name, words := range wordVariables {
		if !slices.Contains(variables, name) {
			t.Errorf("the example lists %v; want %s among them", variables, name)
		}
		for _, line := range strings.Split(readExample(t), "\n") {
			if value, ok := strings.CutPrefix(line, name+"="); ok && !slices.Contains(words, value) {
				t.Errorf("the example gives %s as %q; want one of %v", name, value, words)
			}
		}
	}
}

// pollerStage is a deploy stage of a public environment, whose stored
// SITE_DEPLOYS is deploys.
func pollerStage(t *testing.T, deploys string) *stage {
	t.Helper()
	st := deployStage(t, "check")
	st.eng.addConfig(valuesConfig("check"), withLine(st.example(), "SITE_DEPLOYS", "SITE_DEPLOYS="+deploys))
	return st
}

// Criterion 35: the stack is rendered with POLLER_REPLICAS from the stored
// SITE_DEPLOYS, whatever the environment the script was run in says.
func TestDeploySetsThePollerReplicas(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		environment string
		deploys     string
		extra       []string
		want        string
	}{
		{"poll", "check", "poll", nil, "1"},
		{"poll, 0 given", "check", "poll", []string{"POLLER_REPLICAS=0"}, "1"},
		{"poll, 7 given", "check", "poll", []string{"POLLER_REPLICAS=7"}, "1"},
		{"manual", "check", "manual", nil, "0"},
		{"manual, 1 given", "check", "manual", []string{"POLLER_REPLICAS=1"}, "0"},
		{"local", "local", "", nil, "0"},
		{"local, 1 given", "local", "", []string{"POLLER_REPLICAS=1"}, "0"},
		{"local, poll given", "local", "", []string{"SITE_DEPLOYS=poll", "POLLER_REPLICAS=1"}, "0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := deployStage(t, c.environment)
			if c.environment != "local" {
				st.eng.addConfig(valuesConfig(c.environment), withLine(st.example(), "SITE_DEPLOYS", "SITE_DEPLOYS="+c.deploys))
			}
			st.eng.set("DOCKER_FAIL", "stack:config")
			st.deployRun(c.environment, c.extra...)
			if got := st.eng.configEnv()["POLLER_REPLICAS"]; got != c.want {
				t.Errorf("the stack is rendered with POLLER_REPLICAS=%q; want %q", got, c.want)
			}
		})
	}
}

const pollerOfCheck = "nommie-check_poller"

// Criterion 38: the wait for the main stack passes over the poller, which has
// no running task, and the publish step runs.
func TestDeployWaitPassesOverThePoller(t *testing.T) {
	t.Parallel()
	st := pollerStage(t, "manual")
	st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 0})
	res := st.deployRun("check")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got := st.stacksDeployed(); !slices.Contains(got, "nommie-check-publish") {
		t.Errorf("stacks deployed %v; want the publish step among them", got)
	}
}

// Criterion 38 with an environment that polls: the publish step runs although
// the poller has no running task, and the deploy then fails at its last step.
func TestDeployPublishesWhenThePollerIsDown(t *testing.T) {
	t.Parallel()
	st := pollerStage(t, "poll")
	st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 0})
	res := st.deployRun("check", "POLLER_TIMEOUT=1")
	if got := st.stacksDeployed(); !slices.Contains(got, "nommie-check-publish") {
		t.Errorf("stacks deployed %v (exit %d, stderr %q); want the publish step among them", got, res.code, res.stderr)
	}
}

// A POLLER_TIMEOUT that is not a whole number of seconds above 0 is refused
// before anything is deployed.
func TestDeployRefusesABadPollerTimeout(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"0", "1m", "-5", "x"} {
		t.Run(bad, func(t *testing.T) {
			t.Parallel()
			st := pollerStage(t, "poll")
			res := st.deployRun("check", "POLLER_TIMEOUT="+bad)
			if res.code != 2 || !strings.Contains(res.stderr, "POLLER_TIMEOUT") {
				t.Errorf("exit %d, stderr %q; want 2 and a message naming POLLER_TIMEOUT", res.code, res.stderr)
			}
			if got := st.stacksDeployed(); len(got) != 0 {
				t.Errorf("stacks deployed %v; want none", got)
			}
		})
	}
}

// The tests set a short POLLER_TIMEOUT, so none waits out the default: this
// reads it from the script instead.
func TestDeployWaitsAMinuteForThePollerByDefault(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "scripts", "deploy"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "\nPOLLER_TIMEOUT=${POLLER_TIMEOUT:-60}\n") {
		t.Error("deploy/scripts/deploy does not set POLLER_TIMEOUT=${POLLER_TIMEOUT:-60}")
	}
}

// Criterion 39: after the last check of the site a deploy that polls waits up
// to POLLER_TIMEOUT seconds for the poller.
func TestDeployWaitsForThePoller(t *testing.T) {
	t.Parallel()
	t.Run("a poller that does not run", func(t *testing.T) {
		t.Parallel()
		st := pollerStage(t, "poll")
		st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 0})
		begin := time.Now()
		res := st.deployRun("check", "POLLER_TIMEOUT=3")
		took := time.Since(begin)
		if res.code != 1 {
			t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
		}
		for _, want := range []string{deployTag, "poller", "not running"} {
			if !strings.Contains(res.stderr, want) {
				t.Errorf("log %q does not hold %q", res.stderr, want)
			}
		}
		// The script counts whole seconds, so a limit of 3 can end after 2.
		if took < 2*time.Second || took > 30*time.Second {
			t.Errorf("the deploy took %v; want it to wait about the 3 seconds given", took)
		}
		if got := st.stacksDeployed(); !slices.Contains(got, "nommie-check-publish") {
			t.Errorf("stacks deployed %v; want the site published", got)
		}
		if runs := st.eng.calls("run "); len(runs) != 1 {
			t.Errorf("docker run calls %v; want the one last check of the site", runs)
		}
		st.wantNoLock(t, "check")
	})
	t.Run("a poller that runs", func(t *testing.T) {
		t.Parallel()
		st := pollerStage(t, "poll")
		st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 1})
		if res := st.deployRun("check"); res.code != 0 {
			t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
	})
	t.Run("a poller that starts after the last check", func(t *testing.T) {
		t.Parallel()
		st := pollerStage(t, "poll")
		st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 0})
		var wg sync.WaitGroup
		stop := make(chan struct{})
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					if len(st.eng.calls("run ")) > 0 {
						st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 1})
						return
					}
				}
			}
		}()
		res := st.deployRun("check")
		close(stop)
		wg.Wait()
		if res.code != 0 {
			t.Errorf("exit %d, stderr %q; want 0: the poller was running within the minute", res.code, res.stderr)
		}
	})
	for _, c := range []struct{ name, environment, deploys string }{
		{"an environment that does not poll", "check", "manual"},
		{"local staging", "local", ""},
	} {
		t.Run("nothing is waited for in "+c.name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, c.environment)
			if c.environment != "local" {
				st = pollerStage(t, c.deploys)
			}
			st.eng.setService("nommie-"+c.environment+"_poller", service{Replicas: 1, Running: 0})
			begin := time.Now()
			res := st.deployRun(c.environment)
			if res.code != 0 {
				t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if took := time.Since(begin); took > 30*time.Second {
				t.Errorf("the deploy took %v; want no wait for the poller", took)
			}
		})
	}
}

// The wait for the poller after the last check fails, naming the poller and
// the state, when Swarm rolled its update back or left it paused, although
// the poller restored runs; an update of the poller that completes passes.
func TestDeployFailsWhenThePollersUpdateFails(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"rollback_completed", "paused", "rollback_paused"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			st := pollerStage(t, "poll")
			st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 1})
			st.eng.setUpdates(pollerOfCheck, state)
			begin := time.Now()
			res := st.deployRun("check")
			if res.code != 1 {
				t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			for _, want := range []string{"the site runs " + deployTag, pollerOfCheck, state} {
				if !strings.Contains(res.stderr, want) {
					t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
				}
			}
			if took := time.Since(begin); took > 20*time.Second {
				t.Errorf("the deploy took %v; want it to fail at once", took)
			}
			if got := st.stacksDeployed(); !slices.Contains(got, "nommie-check-publish") {
				t.Errorf("stacks deployed %v; want the site published", got)
			}
			st.wantNoLock(t, "check")
		})
	}
	t.Run("a rollback seen under way", func(t *testing.T) {
		t.Parallel()
		st := pollerStage(t, "poll")
		st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 1})
		st.eng.setUpdates(pollerOfCheck, "rollback_started", "rollback_started", "rollback_completed")
		res := st.deployRun("check")
		if res.code != 1 {
			t.Errorf("exit %d, stderr %q; want 1: the poller restored runs the version before", res.code, res.stderr)
		}
		for _, want := range []string{pollerOfCheck, "rollback_completed"} {
			if !strings.Contains(res.stderr, want) {
				t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
			}
		}
	})
	t.Run("an update that completes", func(t *testing.T) {
		t.Parallel()
		st := pollerStage(t, "poll")
		st.eng.setService(pollerOfCheck, service{Replicas: 1, Running: 1})
		st.eng.setUpdates(pollerOfCheck, "updating", "updating", "completed")
		if res := st.deployRun("check"); res.code != 0 {
			t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
	})
}
