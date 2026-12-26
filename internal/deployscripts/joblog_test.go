package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests run the real deploy/scripts/deploy and check what it says of a
// job whose task does not complete.

// jobNames are the deploy's one-shot jobs.
var jobNames = []string{"migrate", "publish"}

// endJob makes the task of the named job alone end in state. The stand-in has
// one state for every task, so it is wrapped to be given that state only once
// the job's stack has been deployed: every job before it completes.
func endJob(t *testing.T, st *stage, job, state string) {
	t.Helper()
	docker := filepath.Join(st.eng.bin, "docker")
	if err := os.Rename(docker, docker+"-stand-in"); err != nil {
		t.Fatal(err)
	}
	wrapper := `#!/bin/bash
if grep -q "^stack deploy .*-$ENDED_JOB\$" "$DOCKER_LOG" 2>/dev/null; then
  export DOCKER_JOB_STATE=$ENDED_STATE
fi
exec "$0-stand-in" "$@"
`
	if err := os.WriteFile(docker, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	st.eng.set("ENDED_JOB", job)
	st.eng.set("ENDED_STATE", state)
}

// failedJobDeploy runs a deploy of local staging that must fail at the job,
// and checks what every such deploy does.
func failedJobDeploy(t *testing.T, st *stage, job string) result {
	t.Helper()
	res := st.deployRun("local", "REGISTRY_TIMEOUT=3")
	if res.code == 0 {
		t.Fatalf("exit 0; want the deploy to fail, stderr %q", res.stderr)
	}
	if !slices.ContainsFunc(st.eng.calls("stack deploy"), func(call string) bool {
		return strings.HasSuffix(call, "-"+job)
	}) {
		t.Fatalf("the %s job was never run, stderr %q", job, res.stderr)
	}
	if calls := st.eng.calls("service logs"); len(calls) != 0 {
		t.Errorf("calls %v; want `docker service logs` never called", calls)
	}
	st.wantNoLock(t, "local")
	return res
}

func TestDeployShowsTheWholeLogOfAFailedJob(t *testing.T) {
	t.Parallel()
	// Long enough that a tail of it would lose lines.
	var lines []string
	for i := 1; i <= 200; i++ {
		lines = append(lines, fmt.Sprintf("job log line %03d of the test", i))
	}
	for _, job := range jobNames {
		t.Run(job, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "local")
			endJob(t, st, job, "failed")
			st.eng.set("DOCKER_TASK_LOG", strings.Join(lines, "\n"))
			res := failedJobDeploy(t, st, job)

			var missing []string
			for _, line := range lines {
				if !strings.Contains(res.stderr, line) {
					missing = append(missing, line)
				}
			}
			if len(missing) != 0 {
				t.Errorf("stderr lacks %d of the log's %d lines, the first %q: %q", len(missing), len(lines), missing[0], res.stderr)
			}

			calls := st.eng.calls("logs ")
			if len(calls) == 0 {
				t.Fatal("`docker logs` was never called")
			}
			for _, call := range calls {
				args := strings.Fields(call)
				if args[len(args)-1] != "task-container" {
					t.Errorf("call %q; want the log of the task's container, task-container", call)
				}
				// The stand-in prints the whole log whatever it is asked, so
				// a call that asks docker for part of it is caught here.
				for _, arg := range args[1 : len(args)-1] {
					for _, partial := range []string{"--tail", "-n", "--since", "--until"} {
						if arg == partial || strings.HasPrefix(arg, partial+"=") {
							t.Errorf("call %q asks for part of the log", call)
						}
					}
				}
			}
		})
	}
}

func TestDeploySaysARejectedJobHasNoContainer(t *testing.T) {
	t.Parallel()
	for _, job := range jobNames {
		t.Run(job, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "local")
			// DOCKER_TASK_LOG is unset, so the task has no container.
			endJob(t, st, job, "rejected")
			res := failedJobDeploy(t, st, job)

			// The stand-in's error for every task.
			if !strings.Contains(res.stderr, "the fake's task error") {
				t.Errorf("stderr %q; want Swarm's error for the task", res.stderr)
			}
			if !strings.Contains(res.stderr, "no container") {
				t.Errorf("stderr %q; want it to say that the task has no container", res.stderr)
			}
			if calls := st.eng.calls("logs "); len(calls) != 0 {
				t.Errorf("calls %v; want `docker logs` never called", calls)
			}
		})
	}
}

// A log that cannot be read to its end is said to be so, and the deploy still
// ends as one whose job failed.
func TestDeploySaysAFailedJobsLogMayBeIncomplete(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	endJob(t, st, "migrate", "failed")
	st.eng.set("DOCKER_TASK_LOG", "the first line")
	st.eng.set("DOCKER_LOGS_FAIL", "1")
	res := failedJobDeploy(t, st, "migrate")
	for _, want := range []string{"the first line", "may be incomplete", "failed with exit code 1"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q; want %q in it", res.stderr, want)
		}
	}
}
