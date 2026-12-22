package deployscripts_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A signal that reaches the deployer while the version's container is still
// being made, and cannot yet take it, is kept and sent once it can: the deploy
// it starts is stopped, not left to run unwatched.
func TestDeployerUpKeepsASignalUntilTheContainerCanTakeIt(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	made := filepath.Join(t.TempDir(), "made")
	d.eng.set("DOCKER_RUN_BLOCK", "1")
	d.eng.set("DOCKER_RUN_START_WAIT", made)
	var errOut bytes.Buffer
	cmd, err := start(func() *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), filepath.Join(d.deploy, "scripts", "deployer"), "up", "local", nextVersion)
		cmd.Dir = d.root
		cmd.Env = d.env()
		cmd.Stderr = &errOut
		cmd.WaitDelay = 2 * time.Second
		return cmd
	})
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()

	waitFor := func(what string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !done() {
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen\n%s", what, errOut.String())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	starting := filepath.Join(d.eng.state, "run.nommie-local-up.starting")
	waitFor("the container's making", func() bool { _, err := os.Stat(starting); return err == nil })
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	// The kill the trap tried has failed: there was no container yet.
	waitFor("a kill", func() bool { return len(d.eng.calls("kill ")) > 0 })
	if err := os.WriteFile(made, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-ended:
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 143 {
			t.Errorf("the deployer ended with %v, stderr %q; want exit 143, the container's after TERM", err, errOut.String())
		}
	case <-time.After(25 * time.Second):
		t.Fatalf("the deployer did not end: the signal was lost\n%s", errOut.String())
	}
}
