//go:build staging

package stagingcheck

import (
	"testing"
	"time"
)

// Criterion 20: a deploy stopped by `docker stop` (SIGTERM) or by SIGINT
// leaves no lock. The deploy is stopped as soon as its lock exists, so that it
// has changed nothing, and no deploy is needed to restore the stack.
func TestDeployStoppedInItsContainerReleasesTheLock(t *testing.T) {
	requireNoConfig(t, lockConfig("local"), "before the test")
	stops := map[string]func(t *testing.T, container string){
		"docker stop": func(t *testing.T, container string) { mustDocker(t, "stop", container) },
		"SIGINT":      func(t *testing.T, container string) { mustDocker(t, "kill", "--signal", "INT", container) },
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			suffix, err := randomHex(4)
			if err != nil {
				t.Fatal(err)
			}
			container := "nommie-check-stop-" + suffix
			tasksBefore := tasksOfStack(t)
			mustDocker(t, deployerArgs(t, []string{"--detach", "--name", container}, nil, "deploy", "local")...)
			t.Cleanup(func() { _, _ = docker(60*time.Second, "rm", "--force", container) })
			waitForConfig(t, lockConfig("local"), 60*time.Second)

			stop(t, container)
			if out, err := docker(60*time.Second, "wait", container); err != nil {
				t.Fatalf("waiting for the container to end: %v\n%s", err, out)
			}
			requireNoConfig(t, lockConfig("local"), "after the deploy was stopped")
			requireSameTasks(t, tasksBefore, tasksOfStack(t), "a deploy stopped as soon as it began")
		})
	}
}
