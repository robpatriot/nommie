//go:build staging && release

package stagingcheck

import (
	"testing"
	"time"
)

// wantPollerFilesIn checks that the deployer's image holds the program, the
// script of polling and the file it sources.
func wantPollerFilesIn(t *testing.T, image string) {
	t.Helper()
	for _, file := range []string{
		"/deploy/deployer", "/deploy/scripts/poll", "/deploy/scripts/environment-state",
	} {
		if out, err := docker(2*time.Minute, "run", "--rm", "--entrypoint", "test", image, "-f", file); err != nil {
			t.Errorf("%s does not hold %s: %v\n%s", image, file, err, out)
		}
	}
}
