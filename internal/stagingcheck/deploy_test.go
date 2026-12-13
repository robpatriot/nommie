//go:build staging

package stagingcheck

import (
	"errors"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("not a number: %q", s)
	}
	return n
}

// Criterion 21.
func TestDeployAgainWithNothingChanged(t *testing.T) {
	s := sharedSession(t)
	migrateBefore := mustAtoi(t, jobIteration(t, migrateService))
	publishBefore := mustAtoi(t, jobIteration(t, publishService))

	out, _, err := deploy(t, 5*time.Minute)
	if err != nil {
		t.Fatalf("deploy: %v\n%s", err, out)
	}

	if got := mustAtoi(t, jobIteration(t, migrateService)); got <= migrateBefore {
		t.Errorf("migrate run number = %d, want more than %d", got, migrateBefore)
	}
	if got := mustAtoi(t, jobIteration(t, publishService)); got <= publishBefore {
		t.Errorf("publish run number = %d, want more than %d", got, publishBefore)
	}

	migrateTasks := serviceTasks(t, migrateService)
	if len(migrateTasks) == 0 {
		t.Fatal("no migrate task")
	}
	if got := taskState(t, migrateTasks[0]); got != "complete" {
		t.Errorf("newest migrate task is %q, want complete", got)
	}
	const current = "the schema is already current"
	deadline := time.Now().Add(10 * time.Second)
	for {
		logs := serviceLogs(migrateTasks[0], true)
		if strings.Contains(logs, current) {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("migrate log lacks %q:\n%s", current, logs)
			break
		}
		time.Sleep(time.Second)
	}

	publishTasks := serviceTasks(t, publishService)
	if len(publishTasks) == 0 {
		t.Fatal("no publish task")
	}
	if got := taskState(t, publishTasks[0]); got != "complete" {
		t.Errorf("newest publish task is %q, want complete", got)
	}

	requireTwoBackends(t)

	status, _, reply, err := getMe(t.Context(), s.client)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || reply.User.DisplayName != s.name {
		t.Errorf("session made before the deploy: status %d, displayName %q, want 200 and %q", status, reply.User.DisplayName, s.name)
	}
}

// Criterion 22.
func TestDeployWithFailingMigrationLeavesBackends(t *testing.T) {
	restored := false
	t.Cleanup(func() {
		if restored {
			return
		}
		if out, _, err := deploy(t, 5*time.Minute); err != nil {
			t.Errorf("restoring deploy: %v\n%s", err, out)
		}
	})

	before := serviceTasks(t, backendService)
	slices.Sort(before)

	out, elapsed, err := deploy(t, 90*time.Second,
		"MIGRATE_DATABASE_URL=postgres://nommie:nommie-local@postgres:5432/nosuchdb")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("deploy error = %v, want a non-zero exit\n%s", err, out)
	}
	if elapsed >= 60*time.Second {
		t.Errorf("deploy took %s, want under sixty seconds", elapsed)
	}

	migrateTasks := serviceTasks(t, migrateService)
	if len(migrateTasks) == 0 {
		t.Fatal("no migrate task")
	}
	if got := taskState(t, migrateTasks[0]); got == "complete" {
		t.Fatalf("newest migrate task is complete, want a failure")
	}
	taskLog := strings.TrimSpace(serviceLogs(migrateTasks[0], true))
	if taskLog == "" {
		t.Error("the failed migrate task has no log to compare the deploy's output with")
	}
	for _, line := range strings.Split(taskLog, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.Contains(out, line) {
			t.Errorf("deploy output lacks the failed task's log line %q:\n%s", line, out)
		}
	}

	after := serviceTasks(t, backendService)
	slices.Sort(after)
	if !slices.Equal(before, after) {
		t.Errorf("backend task ids changed:\nbefore %v\nafter  %v", before, after)
	}

	out, _, err = deploy(t, 5*time.Minute)
	if err != nil {
		t.Fatalf("next ordinary deploy: %v\n%s", err, out)
	}
	restored = true
	requireTwoBackends(t)
}
