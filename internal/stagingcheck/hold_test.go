//go:build staging

package stagingcheck

import (
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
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

// Criteria 4, 6, 19, 20, 21, 25, 26 and 28, against real Docker: one deploy
// that runs in the background while others are refused, and the deploys and
// resume that follow it.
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

	// Criteria 19 and 21: another deploy, started any way, is refused as busy,
	// with both ways to clear the lock, and leaves the lock it was refused by.
	refused := map[string]func() (string, error){
		"deploy/scripts/deploy": func() (string, error) {
			out, _, err := deploy(t, 60*time.Second)
			return out, err
		},
		"the deployer's container": func() (string, error) {
			return runDeployer(t, 60*time.Second, nil, "up", "local")
		},
		"deploy/scripts/resume": func() (string, error) {
			out, err := exec.Command(filepath.Join(repoRoot(t), "deploy", "scripts", "resume"), "local").CombinedOutput()
			return string(out), err
		},
	}
	for name, attempt := range refused {
		out, err := attempt()
		if err == nil {
			t.Errorf("%s was not refused while a deploy runs:\n%s", name, out)
			continue
		}
		for _, want := range []string{"busy", "deploy/scripts/lock clear local", "unlock local"} {
			if !strings.Contains(out, want) {
				t.Errorf("the refusal of %s does not mention %q:\n%s", name, want, out)
			}
		}
		if got := strings.TrimSpace(mustDocker(t, "config", "inspect", lock, "--format", "{{.ID}}")); got != idWhileRunning {
			t.Errorf("after %s was refused the lock is %s, was %s", name, got, idWhileRunning)
		}
	}

	// Criterion 20: the running deploy ends, and its lock with it.
	out, err := running.wait()
	if err != nil {
		t.Fatalf("the deploy that ran in the background: %v\n%s", err, out)
	}
	requireNoConfig(t, lock, "after a deploy succeeded")
	// Criterion 25.
	if got := holdOf(t); got != "automatic" {
		t.Errorf("the label %s is %q after a deploy with DEPLOY_STARTED_BY=automatic, want automatic", holdLabel, got)
	}

	// Criterion 25: another value is refused, and nothing changes.
	out, _, err = deploy(t, 60*time.Second, "DEPLOY_STARTED_BY=sometimes")
	if err == nil {
		t.Errorf("a deploy with DEPLOY_STARTED_BY=sometimes was not refused:\n%s", out)
	}
	if got := holdOf(t); got != "automatic" {
		t.Errorf("a refused deploy changed the label to %q", got)
	}
	requireNoConfig(t, lock, "after a deploy refused for its DEPLOY_STARTED_BY")

	// Criteria 4, 6 and 25: the next deploy says nothing, so it holds again. It runs through the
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

	// Criterion 26: resume, in the deployer, sets the label and replaces no task.
	out, err = runDeployer(t, 2*time.Minute, nil, "resume", "local")
	if err != nil {
		t.Fatalf("resume: %v\n%s", err, out)
	}
	if got := holdOf(t); got != "automatic" {
		t.Errorf("the label is %q after resume, want automatic", got)
	}
	requireNoConfig(t, lock, "after resume")

	// Criteria 26 and 28: no label change, in either direction, replaced a task.
	requireSameTasks(t, tasksBefore, tasksOfStack(t), "the deploys and resume of an unchanged stack")
	requireTwoBackends(t)
}

// Criterion 26: with no such stack, resume exits 1 and creates nothing.
func TestResumeWithNoStack(t *testing.T) {
	requireNothingOfCheck(t, "before the test")
	for name, attempt := range map[string]func() (string, error){
		"deploy/scripts/resume": func() (string, error) {
			out, err := exec.Command(filepath.Join(repoRoot(t), "deploy", "scripts", "resume"), checkEnvironment).CombinedOutput()
			return string(out), err
		},
		"the deployer's container": func() (string, error) {
			return runDeployer(t, 60*time.Second, nil, "resume", checkEnvironment)
		},
	} {
		out, err := attempt()
		var exit *exec.ExitError
		if err == nil || !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("%s with no stack: %v, want exit 1\n%s", name, err, out)
		}
		requireNothingOfCheck(t, "after a resume of no stack")
		requireNoConfig(t, lockConfig(checkEnvironment), "after a resume of no stack")
	}
}
