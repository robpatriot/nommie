//go:build staging && release

package stagingcheck

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Criterion 8: against the real registry, deploy/scripts/list-tags prints
// exactly the tags pushed for an image, with a page size below their number.
func TestReleaseListTags(t *testing.T) {
	t.Parallel()
	reg := startRegistry(t)
	random, err := randomHex(6)
	if err != nil {
		t.Fatal(err)
	}
	name := "reltest" + random + "/listed"
	image := "127.0.0.1:" + reg.port + "/" + name
	tags := []string{"c0ffee1", "v2030.1.1", "v2030.1.2-rc.1", "v2030.1.2", "latest"}
	for _, tag := range tags {
		makeImage(t, image+":"+tag, "list-"+tag)
		mustDocker(t, "push", image+":"+tag)
	}
	want := slices.Clone(tags)
	slices.Sort(want)

	for _, page := range []string{"2", "1", "100"} {
		t.Run("page size "+page, func(t *testing.T) {
			env := append(relEnv(), "LIST_TAGS_PAGE="+page)
			out, err := relRun(repoRoot(t), env, time.Minute, filepath.Join(repoRoot(t), "deploy", "scripts", "list-tags"), image)
			if err != nil {
				var exit *exec.ExitError
				if errors.As(err, &exit) {
					t.Fatalf("list-tags: exit %d\n%s", exit.ExitCode(), out)
				}
				t.Fatalf("list-tags: %v", err)
			}
			got := strings.Fields(out)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("tags printed %v; want %v", got, want)
			}
		})
	}
}
