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

// Criterion 3: no command, or an unknown one, prints the usage on standard
// error and exits 2; --help prints it and exits 0; an unknown flag exits 2.
func TestDeployerUsage(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	wantUsage := func(t *testing.T, text string) {
		t.Helper()
		for _, want := range []string{"up", "down", "resume", "unlock", "values", "show", "set", "--images-on-host"} {
			if !strings.Contains(text, want) {
				t.Errorf("the usage %q does not mention %q", text, want)
			}
		}
	}
	for name, args := range map[string][]string{
		"no command":                     nil,
		"unknown command":                {"frobnicate"},
		"unknown command with arguments": {"frobnicate", "check"},
	} {
		t.Run(name, func(t *testing.T) {
			res := d.deployer(nil, args...)
			if res.code != 2 {
				t.Errorf("exit %d; want 2", res.code)
			}
			if res.stdout != "" {
				t.Errorf("stdout %q; want the usage on standard error alone", res.stdout)
			}
			wantUsage(t, res.stderr)
		})
	}
	t.Run("--help", func(t *testing.T) {
		res := d.deployer(nil, "--help")
		if res.code != 0 {
			t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		wantUsage(t, res.stdout+res.stderr)
	})
	for name, args := range map[string][]string{
		"alone":              {"--frobnicate"},
		"after a command":    {"up", "check", "--frobnicate"},
		"before the command": {"--frobnicate", "up", "check"},
		"on resume":          {"resume", "check", "--frobnicate"},
	} {
		t.Run("unknown flag "+name, func(t *testing.T) {
			if res := d.deployer(nil, args...); res.code != 2 {
				t.Errorf("exit %d, stderr %q; want 2", res.code, res.stderr)
			}
			d.wantNothingDone(t)
		})
	}
	t.Run("wrong counts of arguments", func(t *testing.T) {
		for _, args := range [][]string{
			{"up"}, {"up", "check", "extra"}, {"resume"}, {"unlock"}, {"unlock", "a", "b"},
			{"values"}, {"values", "check"}, {"values", "check", "show", "extra"},
		} {
			if res := d.deployer(nil, args...); res.code != 2 {
				t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
			}
		}
	})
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

// Criterion 7: for local, or a tag that is not a whole commit, or with the
// flag, nothing is asked of a registry, and the tag deployed is the one the
// image was built with.
func TestDeployerAsksNoRegistry(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, tag, environment string
		extra                  []string
		args                   []string
		wantLog                bool
	}{
		{"local, a whole commit", wholeCommit, "local", nil, []string{"up", "local"}, false},
		{"a dirty build", dirtyTag, "check", nil, []string{"up", "check"}, false},
		{"the flag, a whole commit", wholeCommit, "check", nil, []string{"up", "check", "--images-on-host"}, true},
		{"the flag with manual", wholeCommit, "check", []string{"DEPLOY_STARTED_BY=manual"}, []string{"up", "check", "--images-on-host"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDeployerStage(t, c.tag)
			d.readyToDeploy()
			res := d.deployer(append([]string{"IMAGE_TAG=other"}, c.extra...), c.args...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			// Only the report's status asks, once, for the list of the
			// backend's tags, and only for a public environment.
			maxAsks := 0
			if c.environment != "local" {
				maxAsks = 1
			}
			if n := d.reg.asked(); n > maxAsks {
				t.Errorf("the registry was asked %d times; want at most %d, for the report's status", n, maxAsks)
			}
			if pulls := d.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulled %v", pulls)
			}
			if got := d.deployed(); !strings.HasPrefix(got, "succeeded, started by manual, tag "+c.tag+",") {
				t.Errorf("deploy ran as %q; want %s of the tag %s", got, c.environment, c.tag)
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
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			d := newDeployerStage(t, wholeCommit)
			d.eng.addConfig(valuesConfig("check"), d.example())
			res := d.deployer(nil, "up", environment, "--images-on-host")
			if res.code == 0 {
				t.Fatal("exit 0 with no image on the host")
			}
			want := d.imagesOf("local", wholeCommit)
			if environment != "local" {
				want = d.images[:]
			}
			for _, image := range want {
				if !strings.Contains(res.stderr, image) {
					t.Errorf("stderr %q does not name %s", res.stderr, image)
				}
			}
			// The deploy pulls nothing and asks about no image. Only the
			// report's status may ask, once, for the list of the backend's
			// tags, and only for a public environment.
			maxAsks := 0
			if environment != "local" {
				maxAsks = 1
			}
			if n := d.reg.asked(); n > maxAsks {
				t.Errorf("the registry was asked %d times; want at most %d, for the report's status", n, maxAsks)
			}
			if pulls := d.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulled %v", pulls)
			}
			if calls := d.eng.calls("stack deploy"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
			d.wantNoLock(t, environment)
		})
	}
}

// Criterion 19: a deploy started through the deployer is refused while the
// environment is locked, and the message names both ways to clear it.
func TestDeployerDeployIsRefusedWhileLocked(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	d.eng.addConfig(valuesConfig("check"), d.example())
	d.onHost(d.images[:]...)
	id := d.hold("check", "another deploy")
	res := d.deployer(nil, "up", "check", "--images-on-host")
	wantBusy(t, res, "check")
	d.wantLockHeld(t, "check", id)
	if calls := d.eng.calls("stack"); len(calls) != 0 {
		t.Errorf("a refused deploy ran %v", calls)
	}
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
