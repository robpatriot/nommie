//go:build staging

package stagingcheck

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Criteria 19, 20, 21, 25, 26 and 28, against real Docker, in two deploys:
// one that runs in the background while others are refused, and a later one.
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
			return runDeployer(t, 60*time.Second, nil, "deploy", "local")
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

	// Criterion 25: the next deploy that says nothing holds again.
	out, _, err = deploy(t, 5*time.Minute)
	if err != nil {
		t.Fatalf("deploy: %v\n%s", err, out)
	}
	if got := holdOf(t); got != "manual" {
		t.Errorf("the label is %q after a deploy that said nothing, want manual", got)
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
