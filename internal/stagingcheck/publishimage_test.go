//go:build staging

package stagingcheck

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// publishCheckVolume is a volume of this test's own, never the one local
// staging serves.
const publishCheckVolume = "nommie-publishcheck-test"

// publishImage is the front end's image that local staging's publish step
// ran, without its digest.
func publishImage(t *testing.T) string {
	t.Helper()
	image := strings.TrimSpace(mustDocker(t, "service", "inspect", publishService,
		"--format", "{{.Spec.TaskTemplate.ContainerSpec.Image}}"))
	image, _, _ = strings.Cut(image, "@")
	if image == "" {
		t.Fatalf("no image on service %s", publishService)
	}
	return image
}

// inVolume runs a shell command in the image, as its user, with the test's
// volume at /site, and returns its output.
func inVolume(t *testing.T, image, script string) string {
	t.Helper()
	return mustDocker(t, "run", "--rm", "--user", "65532:65532", "-v", publishCheckVolume+":/site",
		"--entrypoint", "sh", image, "-c", script)
}

// Criterion 11.
func TestImagePublishesAndRemovesFilesReplacedForThirtyDays(t *testing.T) {
	image := publishImage(t)

	_, _ = docker(30*time.Second, "volume", "rm", "-f", publishCheckVolume)
	mustDocker(t, "volume", "create", publishCheckVolume)
	t.Cleanup(func() {
		if out, err := docker(30*time.Second, "volume", "rm", "-f", publishCheckVolume); err != nil {
			t.Logf("removing volume %s: %v\n%s", publishCheckVolume, err, out)
		}
	})

	publish := func() string {
		return mustDocker(t, "run", "--rm", "-v", publishCheckVolume+":/site", image)
	}

	out := publish()
	if lines := strings.Fields(out); len(lines) == 0 || lines[len(lines)-1] != "published" {
		t.Fatalf("first publish output does not end with published:\n%s", out)
	}
	if out := inVolume(t, image, "test -s /site/index.html && echo ok"); strings.TrimSpace(out) != "ok" {
		t.Fatalf("index.html missing or empty after the first publish: %q", out)
	}

	built := strings.Fields(inVolume(t, image, "ls /dist/assets"))
	if len(built) == 0 {
		t.Fatal("the image holds no assets in /dist/assets")
	}
	slices.Sort(built)
	served := strings.Fields(inVolume(t, image, "ls /site/assets"))
	slices.Sort(served)
	if !slices.Equal(served, built) {
		t.Errorf("assets in the volume after the first publish = %v, want the image's %v", served, built)
	}
	listed := strings.Fields(inVolume(t, image, "cat /site/.meta/published"))
	slices.Sort(listed)
	if !slices.Equal(listed, built) {
		t.Errorf(".meta/published after the first publish = %v, want the image's %v", listed, built)
	}

	now := time.Now().UTC()
	stamp := func(age time.Duration) string {
		return now.Add(-age).Format("2006-01-02 15:04:05")
	}
	day := 24 * time.Hour
	inVolume(t, image,
		"touch -d '"+stamp(31*day)+"' /site/assets/planted-31-days.js && "+
			"touch -d '"+stamp(29*day)+"' /site/assets/planted-29-days.js")

	publish()

	got := strings.Fields(inVolume(t, image, "ls /site/assets"))
	if slices.Contains(got, "planted-31-days.js") {
		t.Errorf("file aged 31 days and not in the list is still there: %v", got)
	}
	if !slices.Contains(got, "planted-29-days.js") {
		t.Errorf("file aged 29 days is gone: %v", got)
	}
}
