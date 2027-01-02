package deploy_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/environment"
)

const s = time.Second

// within checks a length of time, allowing for the gap between two looks.
func within(t *testing.T, took, least time.Duration) {
	t.Helper()
	if took < least || took > least+2*s {
		t.Errorf("took %s, want %s", took, least)
	}
}

// Criterion 16: the task of the run just started decides.
func TestJobTask(t *testing.T) {
	run(t, "an older run that failed", func(w *world) { w.older["migrate"] = "failed" },
		func(t *testing.T, w *world, err error) { ok(t, err) })
	for _, state := range []string{"failed", "rejected", "shutdown", "orphaned"} {
		run(t, state, func(w *world) { w.jobs["migrate"] = state }, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			within(t, w.between("deploy migrate", ""), 0)
			if !strings.Contains(w.log.String(), "exit status 7 of migrate") {
				t.Errorf("the log lacks the task's error")
			}
		})
	}
	for _, state := range []string{"pending", "running"} {
		run(t, state+" for ever", func(w *world) { w.jobs["migrate"] = state }, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			within(t, w.between("deploy migrate", ""), 120*s)
			if slices.Contains(w.did, "deploy main") {
				t.Errorf("went on to the main stack")
			}
		})
	}
}

// Criterion 16: the whole log, or why there is none.
func TestJobLog(t *testing.T) {
	for _, c := range []struct {
		name      string
		container string
		fail      string
		shown     bool
		says      string
	}{
		{"the log", "c1", "", true, ""},
		{"no container", "", "", false, "no log"},
		{"the containers cannot be listed", "c1", "ps", false, errDaemon.Error()},
		{"a log that fails", "c1", "logs", true, errDaemon.Error()},
	} {
		run(t, c.name, func(w *world) {
			w.jobs["publish"] = "failed"
			w.jobContainer = c.container
			if c.fail != "" {
				w.fail[c.fail] = errDaemon
			}
		}, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			log := w.log.String()
			if got := strings.Contains(log, "the job's own last words"); got != c.shown {
				t.Errorf("the job's log is shown: %t, want %t", got, c.shown)
			}
			if !strings.Contains(log, c.says) {
				t.Errorf("the log does not say %q", c.says)
			}
		})
	}
}

func running(from time.Duration) task { return task{from, "running"} }

// Criterion 17. The backend wants two tasks. Times are from the deploy of the
// main stack.
func TestConvergence(t *testing.T) {
	converged := func(name string, after time.Duration, prepare func(w *world)) {
		run(t, name, prepare, func(t *testing.T, w *world, err error) {
			ok(t, err)
			within(t, w.between("deploy main", "record the deploy"), after)
		})
	}
	failed := func(name string, after time.Duration, prepare func(w *world)) {
		run(t, name, prepare, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			within(t, w.between("deploy main", ""), after)
			if slices.Contains(w.did, "record the deploy") {
				t.Errorf("recorded a deploy that did not converge")
			}
		})
	}
	backend := func(tasks []task, states ...change) func(w *world) {
		return func(w *world) {
			w.services["backend"].tasks = tasks
			w.services["backend"].states = states
		}
	}

	converged("tasks must have run for 5 seconds", 5*s, backend(nil))
	converged("a task that comes late", 35*s, backend([]task{running(0), running(30 * s)}))
	converged("an update under way", 40*s, backend(nil, change{0, "updating"}, change{40 * s, "completed"}))
	converged("no update", 5*s, backend(nil, change{0, ""}))
	converged("the poller is passed over", 5*s, func(w *world) {
		w.services["poller"].wanted = 1
		w.services["poller"].tasks = []task{}
		w.services["poller"].states = []change{{0, "paused"}}
	})

	failed("too few tasks", 120*s, backend([]task{running(0)}))
	failed("a task that is not running", 120*s, backend([]task{running(0), {0, "starting"}}))
	failed("tasks of an older definition", 120*s, func(w *world) {
		w.services["backend"].tasks = []task{}
		w.services["backend"].old = 2
	})
	failed("another service", 120*s, func(w *world) { w.services["frontend"].tasks = []task{} })
	failed("an update that goes on", 120*s, backend(nil, change{0, "updating"}))

	failed("paused", 10*s, backend([]task{}, change{10 * s, "paused"}))
	failed("rolled back", 10*s, backend(nil, change{0, "updating"}, change{10 * s, "rollback_completed"}))
	failed("a rollback that stopped", 10*s, backend(nil, change{0, "updating"}, change{10 * s, "rollback_paused"}))
	failed("a rollback is waited for", 150*s, backend(nil,
		change{0, "updating"}, change{100 * s, "rollback_started"}, change{150 * s, "rollback_completed"}))
	failed("a rollback that goes on", 220*s, backend(nil,
		change{0, "updating"}, change{100 * s, "rollback_started"}))
	failed("a stopped update waits for another's rollback", 60*s, func(w *world) {
		w.services["frontend"].states = []change{{0, "paused"}}
		w.services["backend"].states = []change{{0, "rollback_started"}, {60 * s, "rollback_completed"}}
	})

	run(t, "Postgres never runs", func(w *world) { w.services["postgres"].tasks = []task{} },
		func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			within(t, w.between("look at the services", ""), 120*s)
		})
	// Postgres settles the same way, before the migration.
	run(t, "Postgres settles before the migration", func(w *world) {
		w.services["postgres"].states = []change{{0, "updating"}, {30 * s, "completed"}}
	}, func(t *testing.T, w *world, err error) {
		ok(t, err)
		within(t, w.between("deploy postgres", "deploy migrate"), 30*s)
	})
}

// Criterion 18.
func TestHold(t *testing.T) {
	for _, c := range []struct {
		name      string
		startedBy string
		states    []change
		held      bool
		unsure    bool
	}{
		{"no update", environment.Manual, []change{{0, ""}}, true, false},
		{"completed", environment.Manual, []change{{0, "completed"}}, true, false},
		{"rolled back", environment.Manual, []change{{0, "rollback_completed"}}, true, false},
		{"paused", environment.Manual, []change{{0, "paused"}}, false, false},
		{"updating still", environment.Manual, []change{{0, "updating"}}, false, true},
		{"rolling back still", environment.Manual, []change{{0, "rollback_started"}}, false, true},
		{"a rollback that stopped", environment.Manual, []change{{0, "rollback_paused"}}, false, true},
		{"rolled back, by the poller", environment.Automatic, []change{{0, "rollback_completed"}}, false, false},
	} {
		run(t, c.name, func(w *world) {
			w.startedBy = c.startedBy
			w.services["backend"].tasks = []task{}
			w.services["backend"].states = c.states
		}, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			if got := slices.Contains(w.did, "hold"); got != c.held {
				t.Errorf("the label was set: %t", got)
			}
			if got := strings.Contains(w.log.String(), "may not be held"); got != c.unsure {
				t.Errorf("the log says that it may not be held: %t, want %t", got, c.unsure)
			}
		})
	}
}

// Docker may refuse the main stack before or after it reaches the backend, whose
// label tells which.
func TestHoldWhenTheMainStackIsRefused(t *testing.T) {
	for _, c := range []struct {
		name, startedBy, label, state string
		held, unsure                  bool
	}{
		{"not reached", environment.Manual, environment.Automatic, "completed", true, false},
		{"not reached, updating still", environment.Manual, environment.Automatic, "updating", false, true},
		{"not reached, paused by an earlier deploy", environment.Manual, environment.Automatic, "paused", false, true},
		{"perhaps reached", environment.Manual, environment.Manual, "", false, true},
		{"by the poller", environment.Automatic, environment.Automatic, "completed", false, false},
	} {
		run(t, c.name, func(w *world) {
			w.startedBy, w.label = c.startedBy, c.label
			w.fail["deploy main"] = errDaemon
			w.services["backend"].states = []change{{0, c.state}}
		}, func(t *testing.T, w *world, err error) {
			if !errors.Is(err, errDaemon) {
				t.Errorf("error %v; want Docker's", err)
			}
			if got := slices.Contains(w.did, "hold"); got != c.held {
				t.Errorf("the label was set: %t", got)
			}
			if got := strings.Contains(w.log.String(), "may not be held"); got != c.unsure {
				t.Errorf("the log says that it may not be held: %t, want %t", got, c.unsure)
			}
		})
	}
}

// Criterion 22.
func TestPoller(t *testing.T) {
	polling := func(prepare func(w *world)) func(w *world) {
		return func(w *world) {
			w.values["SITE_DEPLOYS"] = "poll"
			w.services["poller"].wanted = 1
			prepare(w)
		}
	}
	// The poller is first looked at once the site has answered, 10 seconds or
	// so after the main stack's deploy.
	poller := func(tasks []task, states ...change) func(w *world) {
		return polling(func(w *world) {
			w.services["poller"].tasks = tasks
			w.services["poller"].states = states
		})
	}
	succeeds := func(name string, prepare func(w *world)) {
		run(t, name, prepare, func(t *testing.T, w *world, err error) {
			ok(t, err)
			if got := w.vars["main"]["POLLER_REPLICAS"]; got != "1" {
				t.Errorf("POLLER_REPLICAS=%q, want 1", got)
			}
		})
	}
	fails := func(name string, after time.Duration, prepare func(w *world)) {
		run(t, name, prepare, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			within(t, w.between("look at the poller", ""), after)
		})
	}
	succeeds("running", poller(nil))
	succeeds("running late", poller([]task{running(40 * s)}))
	succeeds("an update that ends", poller(nil, change{0, "updating"}, change{40 * s, "completed"}))
	fails("never running", 60*s, poller([]task{}))
	fails("an update that goes on", 60*s, poller(nil, change{0, "updating"}))
	fails("a rollback that goes on", 60*s, poller(nil, change{0, "rollback_started"}))
	for _, state := range []string{"paused", "rollback_completed", "rollback_paused"} {
		fails(state, 0, poller(nil, change{0, state}))
	}

	// No poller is waited for where the environment does not poll.
	run(t, "manual", func(w *world) {
		w.services["poller"].wanted = 1
		w.services["poller"].tasks = []task{}
	}, func(t *testing.T, w *world, err error) {
		ok(t, err)
		if slices.Contains(w.did, "look at the poller") {
			t.Errorf("waited for a poller")
		}
	})
}
