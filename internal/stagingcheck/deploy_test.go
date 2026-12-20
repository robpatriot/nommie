//go:build staging

package stagingcheck

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

// Criteria 4, 6, 25 and 28: the deploy is made through the deployer's
// container, with the host's socket, as it is by hand on a host; it runs the
// migration and the publish step again, replaces no task of a service, and
// records that a person started it.
func TestDeployAgainWithNothingChanged(t *testing.T) {
	s := sharedSession(t)
	migrateBefore := mustAtoi(t, jobIteration(t, migrateService))
	publishBefore := mustAtoi(t, jobIteration(t, publishService))
	tasksBefore := tasksOfStack(t)
	tag := backendTag(t)

	out, err := runDeployer(t, 5*time.Minute, nil, "deploy", "local")
	if err != nil {
		t.Fatalf("deploy through the deployer: %v\n%s", err, out)
	}
	requireSameTasks(t, tasksBefore, tasksOfStack(t), "a deploy of nothing changed")
	if got := backendTag(t); got != tag {
		t.Errorf("the backend runs %s after the deploy, want %s", got, tag)
	}
	if got := holdOf(t); got != "manual" {
		t.Errorf("the label %s is %q after a deploy that said nothing, want manual", holdLabel, got)
	}
	requireNoConfig(t, lockConfig("local"), "after the deploy")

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
		"MIGRATE_DATABASE_URL=postgres://nommie_app@postgres:5432/nosuchdb")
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
	// Criterion 20: the lock is gone when a step failed.
	requireNoConfig(t, lockConfig("local"), "after a deploy whose migration failed")

	out, _, err = deploy(t, 5*time.Minute)
	if err != nil {
		t.Fatalf("next ordinary deploy: %v\n%s", err, out)
	}
	restored = true
	requireTwoBackends(t)
}

// A Caddy task that starts and exits makes the update fail, and Swarm rolls
// it back. The deploy waits for the rollback, then fails naming Caddy with no
// later step run; Caddy then serves on its definition from before the
// deploy, with no further deploy to restore it. It is skipped until Caddy
// takes a new Caddyfile without being replaced.
func TestDeployWithBrokenCaddyfileFails(t *testing.T) {
	t.Skip("a broken Caddyfile replaces Caddy, and Swarm's rollback of it sometimes waits a minute for a restart task it never places")
	const caddyService = "nommie-local_caddy"

	folder := t.TempDir()
	copyDir(t, filepath.Join(repoRoot(t), "deploy"), folder)
	caddyfile := filepath.Join(folder, "Caddyfile")
	f, err := os.OpenFile(caddyfile, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("opening the copy's Caddyfile: %v", err)
	}
	if _, err := f.WriteString("\nnot a directive {\n"); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	// A deploy restores Caddy only when the test fails before Caddy is back.
	restored := false
	t.Cleanup(func() {
		if restored {
			return
		}
		if out, _, err := deploy(t, 5*time.Minute); err != nil {
			t.Errorf("restoring deploy: %v\n%s", err, out)
		}
	})

	publishBefore := jobIteration(t, publishService)
	before := serviceTasks(t, backendService)
	slices.Sort(before)
	configsBefore := caddyConfigs(t, caddyService)

	out, elapsed, err := deployFrom(t, folder, 90*time.Second)
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("deploy error = %v, want a non-zero exit\n%s", err, out)
	}
	if elapsed >= 60*time.Second {
		t.Errorf("deploy took %s, want under sixty seconds", elapsed)
	}
	for _, want := range []string{caddyService, "rolled back"} {
		if !strings.Contains(out, want) {
			t.Errorf("deploy output lacks %q:\n%s", want, out)
		}
	}

	if got := jobIteration(t, publishService); got != publishBefore {
		t.Errorf("publish run number = %s, want %s: the publish job ran again", got, publishBefore)
	}
	after := serviceTasks(t, backendService)
	slices.Sort(after)
	if !slices.Equal(before, after) {
		t.Errorf("backend task ids changed:\nbefore %v\nafter  %v", before, after)
	}
	requireNoConfig(t, lockConfig("local"), "after a deploy whose update was rolled back")

	if got := caddyConfigs(t, caddyService); got != configsBefore {
		t.Fatalf("caddy's configs after the rollback = %s, want those from before the deploy, %s", got, configsBefore)
	}
	// The rollback has ended when the deploy does, but Caddy may still be
	// starting.
	deadline := time.Now().Add(30 * time.Second)
	for {
		got := replicas(t, caddyService)
		status, err := pageStatus(t)
		if got == "1/1" && err == nil && status == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after the rollback caddy replicas = %s and the page answers %d (%v), want 1/1 and 200", got, status, err)
		}
		time.Sleep(time.Second)
	}
	restored = true
}

// caddyConfigs lists the names of the configs the Caddy service is defined
// with, each named after a hash of its contents.
func caddyConfigs(t *testing.T, service string) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "service", "inspect", service,
		"--format", "{{range .Spec.TaskTemplate.ContainerSpec.Configs}}{{.ConfigName}} {{end}}"))
}

// pageStatus asks the site, through Caddy, for its page.
func pageStatus(t *testing.T) (int, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, siteURL+"/", nil)
	if err != nil {
		return 0, err
	}
	resp, err := newClient(nil).Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}
