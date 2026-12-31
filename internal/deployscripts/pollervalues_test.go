package deployscripts_test

import (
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

const pollerOfCheck = "nommie-check_poller"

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
