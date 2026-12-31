//go:build staging && release

package stagingcheck

import (
	"testing"
	"time"
)

// wantPollerFilesIn checks that the deployer's image holds the program and the
// file that names the commit it deploys.
func wantPollerFilesIn(t *testing.T, image string) {
	t.Helper()
	for _, file := range []string{"/deploy/deployer", "/deploy/built-from"} {
		if out, err := docker(2*time.Minute, "run", "--rm", "--entrypoint", "test", image, "-f", file); err != nil {
			t.Errorf("%s does not hold %s: %v\n%s", image, file, err, out)
		}
	}
}
