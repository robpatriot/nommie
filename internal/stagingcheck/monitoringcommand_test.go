//go:build staging && monitoring

package stagingcheck

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Compose does not replace a container whose configuration changed: the hash
// that deploy/scripts/monitoring puts in a label does.
func TestMonitoringUpReplacesOnlyTheReaderOfAChangedFile(t *testing.T) {
	monUp(t)
	t.Cleanup(func() { monUp(t) })
	before := monIDs(t)
	folder := copiedDeploy(t)
	marker := newMarker(t)
	appendToFile(t, filepath.Join(folder, "alloy-config.alloy"), "\n// "+marker+"\n")
	if r := runMonitoringIn(t, folder, 5*time.Minute, "local", "up"); r.code != 0 {
		t.Fatalf("up from a copy of deploy/ exited %d:\n%s", r.code, r.all())
	}
	after := monIDs(t)

	if after[monAlloy] == before[monAlloy] {
		t.Error("a change of Alloy's file did not replace Alloy")
	}
	// docker cp writes the file to standard output as an archive.
	if out := mustDocker(t, "cp", after[monAlloy]+":/etc/alloy/config.alloy", "-"); !strings.Contains(out, marker) {
		t.Error("Alloy does not hold the new contents of its file")
	}
	before[monAlloy] = after[monAlloy]
	if !maps.Equal(after, before) {
		t.Errorf("a change of Alloy's file replaced more than Alloy:\nwant %v\ngot  %v", before, after)
	}
}
