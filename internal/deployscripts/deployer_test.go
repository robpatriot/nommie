package deployscripts_test

import (
	"strings"
	"testing"
)

const (
	wholeCommit = "0123456789abcdef0123456789abcdef01234567"
	dirtyTag    = wholeCommit + "-dirty-20261216T101010"
)

// deployerStage is a stage as the deployer's image holds it, built with a tag.
type deployerStage struct {
	*stage
	reg    *fakeRegistry
	tag    string
	images [4]string // as named on the host and in the registry
	log    string    // what the runs of the deployer said on standard error
}

func newDeployerStage(t *testing.T, tag string) *deployerStage {
	t.Helper()
	st := newStage(t)
	d := &deployerStage{stage: st, reg: newFakeRegistry(t), tag: tag}
	addr := hostOf(d.reg.srv)
	st.write("deploy/registry", addr+"/owner\n", 0o644)
	st.write("deploy/built-from", tag+"\n", 0o644)
	tags := [4]string{st.caddyTag(), tag, tag, tag}
	for i, n := range imageNames {
		key := "owner/" + n + ":" + tags[i]
		d.reg.set(key, 200)
		d.images[i] = addr + "/" + key
	}
	return d
}

func (d *deployerStage) onHost(images ...string) {
	d.eng.set("DOCKER_HAVE", strings.Join(images, " "))
}

// deployed is how the deploys that held the lock ended, one a line, each with
// who started it, the tag and the version.
func (d *deployerStage) deployed() string {
	var out strings.Builder
	for _, m := range outcomeLine.FindAllStringSubmatch(d.log, -1) {
		out.WriteString(m[1] + "\n")
	}
	return out.String()
}

func (d *deployerStage) deployer(extra []string, args ...string) result {
	d.tb.Helper()
	res := d.runWith(extra, "", "deployer", args...)
	d.log += res.stderr
	return res
}

// readyToDeploy stores check's values and puts the images of both environments
// on the host.
func (d *deployerStage) readyToDeploy() {
	d.eng.addConfig(valuesConfig("check"), d.example())
	d.onHost(append(d.imagesOf("local", d.tag), d.images[:]...)...)
}

func (d *deployerStage) wantNothingDone(t *testing.T) {
	t.Helper()
	if got := d.deployed(); got != "" {
		t.Errorf("deployed %q; want nothing deployed", got)
	}
	if pulls := d.eng.calls("pull "); len(pulls) != 0 {
		t.Errorf("pulled %v; want nothing pulled", pulls)
	}
}

// Criterion 7: for a public environment the deployer brings the images of the
// commit it was built from to the host, and then deploys that tag.
func TestDeployerBringsTheImagesThenDeploys(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	d.readyToDeploy()
	d.eng.set("DOCKER_SELF_IMAGE", "registry.example/owner/nommie-deployer:v2027.3.1")
	// A tag and a version in the caller's environment play no part.
	res := d.deployer([]string{
		"HOSTNAME=0123abcd4567", "DEPLOY_STARTED_BY=automatic", "IMAGE_TAG=v2026.12.7", "DEPLOY_VERSION=v2020.1.1",
	}, "up", "check")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	pulls := d.eng.calls("pull ")
	if len(pulls) != 4 {
		t.Fatalf("pulls %v; want four", pulls)
	}
	for i, image := range d.images {
		if !strings.HasSuffix(pulls[i], image) {
			t.Errorf("pull %d is %q; want %s", i, pulls[i], image)
		}
	}
	calls := d.eng.calls("")
	if locked := indexWithPrefix(calls, "config create "); locked < lastCall(calls, "pull ") {
		t.Errorf("the lock is taken at call %d of %v; want it after the pulls", locked, calls)
	}
	if got, want := d.deployed(), "succeeded, started by automatic, tag "+wholeCommit+", version v2027.3.1\n"; got != want {
		t.Errorf("deployed %q; want %q", got, want)
	}
	for _, call := range d.eng.calls("container inspect") {
		if !strings.HasSuffix(strings.TrimSpace(call), "0123abcd4567") {
			t.Errorf("docker call %q; want the container named by HOSTNAME", call)
		}
	}
}

// For a tag that is not a whole commit, or with the flag, nothing is asked of a registry, and the tag deployed is the one the
// image was built with.
func TestDeployerAsksNoRegistry(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, tag string
		args      []string
		wantLog   bool
	}{
		{"a dirty build", dirtyTag, []string{"up", "check"}, false},
		{"the flag, a whole commit", wholeCommit, []string{"up", "check", "--images-on-host"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDeployerStage(t, c.tag)
			d.readyToDeploy()
			res := d.deployer([]string{"IMAGE_TAG=other"}, c.args...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			// Only the report's status asks, once, for the list of the
			// backend's tags.
			if n := d.reg.asked(); n > 1 {
				t.Errorf("the registry was asked %d times; want at most once, for the report's status", n)
			}
			if pulls := d.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulled %v", pulls)
			}
			if got := d.deployed(); !strings.HasPrefix(got, "succeeded, started by manual, tag "+c.tag+",") {
				t.Errorf("deploy ran as %q; want the tag %s", got, c.tag)
			}
			if c.wantLog && !strings.Contains(strings.ToLower(res.stderr), "pull") {
				t.Errorf("stderr %q does not say that nothing is pulled", res.stderr)
			}
		})
	}
}

// Criterion 7, with criterion 10: with the flag, every image must be on the
// host already, or the deploy is refused naming each one missing.
func TestDeployerWithTheFlagNamesEveryMissingImage(t *testing.T) {
	t.Parallel()
	const environment = "check"
	d := newDeployerStage(t, wholeCommit)
	d.eng.addConfig(valuesConfig("check"), d.example())
	res := d.deployer(nil, "up", environment, "--images-on-host")
	if res.code == 0 {
		t.Fatal("exit 0 with no image on the host")
	}
	for _, image := range d.images {
		if !strings.Contains(res.stderr, image) {
			t.Errorf("stderr %q does not name %s", res.stderr, image)
		}
	}
	// The deploy pulls nothing and asks about no image. Only the
	// report's status may ask, once, for the list of the backend's
	// tags.
	if n := d.reg.asked(); n > 1 {
		t.Errorf("the registry was asked %d times; want at most once, for the report's status", n)
	}
	if pulls := d.eng.calls("pull "); len(pulls) != 0 {
		t.Errorf("pulled %v", pulls)
	}
	if calls := d.eng.calls("stack deploy"); len(calls) != 0 {
		t.Errorf("a refused deploy ran %v", calls)
	}
	d.wantNoLock(t, environment)
}

// An image that the registry has not stops the deploy before the lock is taken.
func TestDeployerWithAnImageNotPublished(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	d.readyToDeploy()
	_, key, _ := strings.Cut(d.images[3], "/")
	d.reg.set(key, 404)
	res := d.deployer(nil, "up", "check")
	if res.code != 1 || !strings.Contains(res.stderr, d.images[3]) {
		t.Errorf("exit %d, stderr %q; want 1 and %s named", res.code, res.stderr, d.images[3])
	}
	d.wantNothingDone(t)
	if calls := d.eng.calls("config create"); len(calls) != 0 {
		t.Errorf("a refused deploy ran %v", calls)
	}
}
