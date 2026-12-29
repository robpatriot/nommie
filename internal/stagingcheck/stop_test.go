//go:build staging

package stagingcheck

import (
	"testing"
	"time"
)

// A deploy stopped by `docker stop` leaves no lock: the signal reaches the
// script inside the deployer's container. The deploy is stopped as soon as its
// lock exists, so that it has changed nothing, and no deploy is needed to
// restore the stack.
func TestDeployStoppedInItsContainerReleasesTheLock(t *testing.T) {
	requireNoConfig(t, lockConfig("local"), "before the test")
	suffix, err := randomHex(4)
	if err != nil {
		t.Fatal(err)
	}
	container := "nommie-check-stop-" + suffix
	tasksBefore := tasksOfStack(t)
	mustDocker(t, deployerArgs(t, []string{"--detach", "--name", container}, nil, "up", "local")...)
	t.Cleanup(func() { _, _ = docker(60*time.Second, "rm", "--force", container) })
	waitForConfig(t, lockConfig("local"), 60*time.Second)

	mustDocker(t, "stop", container)
	requireNoConfig(t, lockConfig("local"), "after the deploy was stopped")
	requireSameTasks(t, tasksBefore, tasksOfStack(t), "a deploy stopped as soon as it began")
}
