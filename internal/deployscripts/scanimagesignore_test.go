package deployscripts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The accepted findings of the image scan, as scripts/scan-images applies them.

// A finding of the deployer that the file does not name is reported, beside one
// that it leaves out.
func TestScanImagesReportsWhatTheIgnoreFileDoesNotName(t *testing.T) {
	t.Parallel()
	named := siVuln{"CVE-2026-4000", "busybox", "1.37.0", "1.37.1", "HIGH"}
	unnamed := siVuln{"CVE-2026-4001", "openssl", "3.5.0", "3.5.1", "CRITICAL"}
	x := newSIRepo(t)
	x.write("deploy/trivyignore.yaml", ciFile(ciGood(named.VulnerabilityID)))
	c := x.commitAll()
	x.publish(c)
	images := x.images(t, c, siCaddy)
	x.found(t, images[siDeployer], []siVuln{named, unnamed})

	res := x.scan()
	wantExit(t, res, 1)
	wantFinding(t, output(res), images, images[siDeployer], unnamed)
	if strings.Contains(output(res), named.VulnerabilityID) {
		t.Errorf("the ignored finding is reported:\n%s", output(res))
	}
}

func TestScanImagesWithoutTheIgnoreFile(t *testing.T) {
	t.Parallel()
	x, _ := siPublished(t)
	if err := os.Remove(filepath.Join(x.dir, "deploy", "trivyignore.yaml")); err != nil {
		t.Fatal(err)
	}
	wantExit(t, x.scan(), 2)
}
