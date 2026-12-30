//go:build staging

package stagingcheck

import (
	"net/http"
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

// Against real Docker: one deploy that runs in the background while another is
// refused, and the deploy and resume that follow it.
//
// A deploy by a person holds the environment (label manual) and `resume`
// lifts the hold (label automatic), by a change of the service that replaces
// no task. The order below makes each label change come from the step under
// test: automatic by a deploy that says so, manual by one that says nothing,
// automatic again by resume.
func TestDeployLockAndHold(t *testing.T) {
	requireTwoBackends(t)
	requireNoConfig(t, lockConfig("local"), "before the test")
	tasksBefore := tasksOfStack(t)
	lock := lockConfig("local")

	// A deploy that says it is automatic, running.
	running := startDeploy(t, "DEPLOY_STARTED_BY=automatic")
	waitForConfig(t, lock, 60*time.Second)
	idWhileRunning := strings.TrimSpace(mustDocker(t, "config", "inspect", lock, "--format", "{{.ID}}"))

	// Another deploy is refused as busy, with both ways to clear the lock, and
	// leaves the lock it was refused by.
	out, err := runDeployer(t, 60*time.Second, nil, "up", "local")
	if err == nil {
		t.Errorf("a second deploy was not refused while one runs:\n%s", out)
	}
	for _, want := range []string{"busy", "deploy/scripts/lock clear local", "unlock local"} {
		if !strings.Contains(out, want) {
			t.Errorf("the refusal does not mention %q:\n%s", want, out)
		}
	}
	if got := strings.TrimSpace(mustDocker(t, "config", "inspect", lock, "--format", "{{.ID}}")); got != idWhileRunning {
		t.Errorf("after a deploy was refused the lock is %s, was %s", got, idWhileRunning)
	}

	// The running deploy ends, and its lock with it.
	out, err = running.wait(5 * time.Minute)
	if err != nil {
		t.Fatalf("the deploy that ran in the background: %v\n%s", err, out)
	}
	requireNoConfig(t, lock, "after a deploy succeeded")
	if got := holdOf(t); got != "automatic" {
		t.Errorf("the label %s is %q after a deploy with DEPLOY_STARTED_BY=automatic, want automatic", holdLabel, got)
	}

	// The next deploy says nothing, so it holds again. It runs through the
	// deployer's container, started under a version's name, which the label
	// records, and it runs the migration and publish jobs again. The session
	// made before it still works.
	session := sharedSession(t)
	tag := backendTag(t)
	migrateBefore := mustAtoi(t, jobIteration(t, migrateService))
	publishBefore := mustAtoi(t, jobIteration(t, publishService))
	const version = "v2099.1.1"
	versionImage := "nommie-deployer:" + version
	mustDocker(t, "image", "tag", deployerImage(t), versionImage)
	t.Cleanup(func() {
		if out, err := docker(time.Minute, "image", "rm", versionImage); err != nil {
			t.Logf("removing the tag %s: %v\n%s", versionImage, err, out)
		}
		// What an ordinary deploy of local staging records, so that no later
		// status names a version that does not exist. A label of the service
		// replaces no task.
		if out, err := docker(time.Minute, "service", "update", "--detach", "--label-add",
			versionLabel+"=none", backendService); err != nil {
			t.Errorf("setting the label %s back to none: %v\n%s", versionLabel, err, out)
		}
	})

	out, err = runDeployerAs(versionImage, 5*time.Minute, nil, "up", "local")
	if err != nil {
		t.Fatalf("deploy through the deployer: %v\n%s", err, out)
	}
	if got := backendTag(t); got != tag {
		t.Errorf("the backend runs %s after the deploy, want %s", got, tag)
	}
	if got := holdOf(t); got != "manual" {
		t.Errorf("the label is %q after a deploy that said nothing, want manual", got)
	}
	if got := versionOf(t); got != version {
		t.Errorf("the label %s is %q after a deploy by %s, want %s", versionLabel, got, versionImage, version)
	}
	requireNoConfig(t, lock, "after the deploy that said nothing")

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
		logs := mustTaskLogs(t, taskLabel, migrateTasks[0])[0].text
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
	status, _, reply, err := getMe(t.Context(), session.client)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || reply.User.DisplayName != session.name {
		t.Errorf("session made before the deploy: status %d, displayName %q, want 200 and %q", status, reply.User.DisplayName, session.name)
	}

	// Resume, in the deployer, sets the label and replaces no task.
	out, err = runDeployer(t, 2*time.Minute, nil, "resume", "local")
	if err != nil {
		t.Fatalf("resume: %v\n%s", err, out)
	}
	if got := holdOf(t); got != "automatic" {
		t.Errorf("the label is %q after resume, want automatic", got)
	}
	requireNoConfig(t, lock, "after resume")

	// No label change, in either direction, replaced a task.
	requireSameTasks(t, tasksBefore, tasksOfStack(t), "the deploys and resume of an unchanged stack")
	requireTwoBackends(t)
}
