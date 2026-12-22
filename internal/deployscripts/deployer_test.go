package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	wholeCommit = "0123456789abcdef0123456789abcdef01234567"
	dirtyTag    = wholeCommit + "-dirty-20261216T101010"
)

// stubDeploy stands for deploy/scripts/deploy: it records how it was called
// and how many images had been pulled by then.
const stubDeploy = `#!/usr/bin/env bash
pulled=$(grep -c '^pull ' "$DOCKER_LOG" || true)
echo "deploy $* tag=$IMAGE_TAG by=${DEPLOY_STARTED_BY-unset} pulled=$pulled" >> "$DEPLOY_MARKER"
exit "${DEPLOY_EXIT:-0}"
`

// deployerStage is a stage as the deployer's image holds it, built with a tag.
type deployerStage struct {
	*stage
	reg    *fakeRegistry
	tag    string
	images [4]string // as named on the host and in the registry
	marker string
}

func newDeployerStage(t *testing.T, tag string, realDeploy bool) *deployerStage {
	t.Helper()
	st := newStage(t)
	d := &deployerStage{stage: st, reg: newFakeRegistry(t), tag: tag}
	addr := hostOf(d.reg.srv)
	st.write("deploy/registry", addr+"/owner\n", 0o644)
	st.write("deploy/built-from", tag+"\n", 0o644)
	d.marker = filepath.Join(t.TempDir(), "deployed")
	st.eng.set("DEPLOY_MARKER", d.marker)
	if !realDeploy {
		st.write("deploy/scripts/deploy", stubDeploy, 0o755)
	}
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

func (d *deployerStage) deployed() string {
	body, err := os.ReadFile(d.marker)
	if err != nil {
		return ""
	}
	return string(body)
}

func (d *deployerStage) deployer(extra []string, args ...string) result {
	d.tb.Helper()
	return d.runWith(extra, "", "deployer", args...)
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
	d := newDeployerStage(t, wholeCommit, false)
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
	d := newDeployerStage(t, wholeCommit, false)
	// The name the container was started under, and a tag in the caller's
	// environment, play no part.
	res := d.deployer([]string{"IMAGE_TAG=v2026.12.7"}, "up", "check")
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
	if got, want := d.deployed(), "deploy check tag="+wholeCommit+" by=unset pulled=4\n"; got != want {
		t.Errorf("deploy ran as %q; want %q", got, want)
	}
}

func TestDeployerPassesWhoStartedTheDeploy(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	if res := d.deployer([]string{"DEPLOY_STARTED_BY=automatic"}, "up", "check"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got := d.deployed(); !strings.Contains(got, "by=automatic") {
		t.Errorf("deploy ran as %q; want DEPLOY_STARTED_BY=automatic", got)
	}
}

// stubDeployVersion stands for deploy/scripts/deploy: it records the version
// the deployer passes it. An unset or empty one is the label none.
const stubDeployVersion = `#!/usr/bin/env bash
echo "version=${DEPLOY_VERSION:-none}" >> "$DEPLOY_MARKER"
exit 0
`

// The deployer reads the name its own container was started under from
// Docker, found by $HOSTNAME, and passes deploy/scripts/deploy the version in
// it.
func TestDeployerPassesTheVersionItWasStartedAs(t *testing.T) {
	t.Parallel()
	const digest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := []struct {
		name, ref, want string
	}{
		{"a version tag", "registry.example/owner/nommie-deployer:v2027.3.1", "v2027.3.1"},
		{"a candidate tag", "registry.example/owner/nommie-deployer:v2027.3.1-rc.2", "v2027.3.1-rc.2"},
		{"a version tag of two digits", "registry.example/owner/nommie-deployer:v2099.12.10", "v2099.12.10"},
		{"a commit tag", "registry.example/owner/nommie-deployer:" + wholeCommit, "none"},
		{"a dirty tag", "registry.example/owner/nommie-deployer:" + dirtyTag, "none"},
		{"a tag that is not a version", "registry.example/owner/nommie-deployer:latest", "none"},
		{"a tag that is a month", "registry.example/owner/nommie-deployer:v2027.3", "none"},
		{"a tag that is release zero", "registry.example/owner/nommie-deployer:v2027.3.0", "none"},
		{"no tag", "registry.example/owner/nommie-deployer", "none"},
		{"a registry with a port and a version tag", "localhost:5000/owner/nommie-deployer:v2027.3.1", "v2027.3.1"},
		{"a registry with a port and no tag", "localhost:5000/owner/nommie-deployer", "none"},
		{"a registry with a port and a commit tag", "localhost:5000/owner/nommie-deployer:" + wholeCommit, "none"},
		{"a version tag and a digest", "registry.example/owner/nommie-deployer:v2027.3.1" + digest, "v2027.3.1"},
		{"a commit tag and a digest", "registry.example/owner/nommie-deployer:" + wholeCommit + digest, "none"},
		{"a digest and no tag", "registry.example/owner/nommie-deployer" + digest, "none"},
		{"a registry with a port, a digest and no tag", "localhost:5000/owner/nommie-deployer" + digest, "none"},
		{"a registry with a port, a version tag and a digest", "localhost:5000/owner/nommie-deployer:v2027.3.1" + digest, "v2027.3.1"},
		{"a name alone with a version tag", "nommie-deployer:v2027.3.1", "v2027.3.1"},
		{"a name alone", "nommie-deployer", "none"},
	}
	for _, environment := range []string{"check", "local"} {
		for _, c := range cases {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				d := newDeployerStage(t, wholeCommit, false)
				d.write("deploy/scripts/deploy", stubDeployVersion, 0o755)
				d.onHost(d.images[:]...)
				d.eng.set("DOCKER_SELF_IMAGE", c.ref)
				res := d.deployer([]string{"HOSTNAME=0123abcd4567"}, "up", environment)
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if got, want := d.deployed(), "version="+c.want+"\n"; got != want {
					t.Errorf("deploy ran as %q; want %q", got, want)
				}
			})
		}
	}
	t.Run("the container is found by HOSTNAME", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		d.write("deploy/scripts/deploy", stubDeployVersion, 0o755)
		d.eng.set("DOCKER_SELF_IMAGE", "registry.example/owner/nommie-deployer:v2027.3.1")
		if res := d.deployer([]string{"HOSTNAME=0123abcd4567"}, "up", "check"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		calls := d.eng.calls("container inspect")
		if len(calls) == 0 {
			t.Fatal("the deployer never asked Docker about its container")
		}
		for _, call := range calls {
			if !strings.HasSuffix(strings.TrimSpace(call), "0123abcd4567") {
				t.Errorf("docker call %q; want the container named by HOSTNAME", call)
			}
		}
	})
	t.Run("Docker cannot say", func(t *testing.T) {
		for _, environment := range []string{"check", "local"} {
			d := newDeployerStage(t, wholeCommit, false)
			d.write("deploy/scripts/deploy", stubDeployVersion, 0o755)
			d.onHost(d.images[:]...)
			res := d.deployer([]string{"HOSTNAME=0123abcd4567"}, "up", environment)
			if res.code != 0 {
				t.Fatalf("%s: exit %d, stderr %q; want the deploy to go on", environment, res.code, res.stderr)
			}
			if got, want := d.deployed(), "version=unknown\n"; got != want {
				t.Errorf("%s: deploy ran as %q; want %q", environment, got, want)
			}
		}
	})
	t.Run("the caller's DEPLOY_VERSION is not used", func(t *testing.T) {
		for _, c := range []struct{ name, ref, want string }{
			{"a version tag", "registry.example/owner/nommie-deployer:v2027.3.1", "v2027.3.1"},
			{"a commit tag", "registry.example/owner/nommie-deployer:" + wholeCommit, "none"},
			{"no answer", "", "unknown"},
		} {
			t.Run(c.name, func(t *testing.T) {
				d := newDeployerStage(t, wholeCommit, false)
				d.write("deploy/scripts/deploy", stubDeployVersion, 0o755)
				if c.ref != "" {
					d.eng.set("DOCKER_SELF_IMAGE", c.ref)
				}
				res := d.deployer([]string{"HOSTNAME=0123abcd4567", "DEPLOY_VERSION=v2020.1.1"}, "up", "check")
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if got, want := d.deployed(), "version="+c.want+"\n"; got != want {
					t.Errorf("deploy ran as %q; want %q", got, want)
				}
			})
		}
	})
}

// Criterion 7: an answer of absent or denied is refused.
func TestDeployerRefusesAnImageAbsentOrDenied(t *testing.T) {
	t.Parallel()
	for i, name := range imageNames {
		for kind, status := range map[string]int{"absent": 404, "denied": 403, "unauthorised": 401} {
			t.Run(name+" "+kind, func(t *testing.T) {
				d := newDeployerStage(t, wholeCommit, false)
				_, key, _ := strings.Cut(d.images[i], "/")
				d.reg.set(key, status)
				d.onHost(d.images[:]...)
				res := d.deployer(nil, "up", "check")
				if res.code == 0 {
					t.Fatal("exit 0")
				}
				if !strings.Contains(res.stderr, name) {
					t.Errorf("stderr %q does not name %s", res.stderr, name)
				}
				d.wantNothingDone(t)
			})
		}
	}
}

// Criterion 7: a registry that cannot be reached leaves the images on the
// host to be used.
func TestDeployerWithTheRegistryUnreachable(t *testing.T) {
	t.Parallel()
	t.Run("the deployer's image not on the host", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		d.reg.srv.Close()
		d.onHost(d.images[0], d.images[1], d.images[3])
		wantRefusedNaming(t, d, d.images[2])
	})
	// An answer of 500 or 429 is the registry unable to say, like no
	// connection: the images on the host are used, and only one missing is
	// refused.
	for mode, cannotSay := range map[string]func(d *deployerStage){
		"no connection": func(d *deployerStage) { d.reg.srv.Close() },
		"answers 500":   func(d *deployerStage) { d.allAnswer(500) },
		"answers 429":   func(d *deployerStage) { d.allAnswer(429) },
	} {
		t.Run(mode+", every image on the host", func(t *testing.T) {
			d := newDeployerStage(t, wholeCommit, false)
			cannotSay(d)
			d.onHost(d.images[:]...)
			if res := d.deployer(nil, "up", "check"); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if d.deployed() == "" {
				t.Error("nothing was deployed")
			}
		})
		t.Run(mode+", the front end not on the host", func(t *testing.T) {
			d := newDeployerStage(t, wholeCommit, false)
			cannotSay(d)
			d.onHost(d.images[0], d.images[2], d.images[3])
			wantRefusedNaming(t, d, d.images[1])
		})
	}
}

// Criterion 7: the registry has the images but Docker cannot pull them; the
// deploy goes on with the images on the host.
func TestDeployerWhenDockerCannotPull(t *testing.T) {
	t.Parallel()
	t.Run("every image on the host", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		d.eng.set("DOCKER_PULL_FAIL", "1")
		d.onHost(d.images[:]...)
		if res := d.deployer(nil, "up", "check"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if d.deployed() == "" {
			t.Error("nothing was deployed")
		}
	})
	t.Run("the backend not on the host", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		d.eng.set("DOCKER_PULL_FAIL", "1")
		d.onHost(d.images[:3]...)
		wantRefusedNaming(t, d, d.images[3])
	})
}

func (d *deployerStage) allAnswer(status int) {
	for _, image := range d.images {
		_, key, _ := strings.Cut(image, "/")
		d.reg.set(key, status)
	}
}

// wantRefusedNaming deploys and wants a refusal that names the image, with
// nothing deployed.
func wantRefusedNaming(t *testing.T, d *deployerStage, image string) {
	t.Helper()
	res := d.deployer(nil, "up", "check")
	if res.code == 0 || !strings.Contains(res.stderr, image) {
		t.Errorf("exit %d, stderr %q; want a refusal naming %s", res.code, res.stderr, image)
	}
	if got := d.deployed(); got != "" {
		t.Errorf("deployed %q", got)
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
		{"a tag that is no commit", "v2026.12.7", "check", nil, []string{"up", "check"}, false},
		{"a short commit", wholeCommit[:12], "check", nil, []string{"up", "check"}, false},
		{"the flag, a whole commit", wholeCommit, "check", nil, []string{"up", "check", "--images-on-host"}, true},
		{"the flag, a dirty build", dirtyTag, "check", nil, []string{"up", "check", "--images-on-host"}, true},
		{"the flag, local", wholeCommit, "local", nil, []string{"up", "local", "--images-on-host"}, true},
		{"the flag with manual", wholeCommit, "check", []string{"DEPLOY_STARTED_BY=manual"}, []string{"up", "check", "--images-on-host"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDeployerStage(t, c.tag, false)
			res := d.deployer(append([]string{"IMAGE_TAG=other"}, c.extra...), c.args...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if n := d.reg.asked(); n != 0 {
				t.Errorf("the registry was asked %d times; want never", n)
			}
			if pulls := d.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulled %v", pulls)
			}
			if got := d.deployed(); !strings.HasPrefix(got, "deploy "+c.environment+" tag="+c.tag+" ") {
				t.Errorf("deploy ran as %q; want %s of the tag %s", got, c.environment, c.tag)
			}
			if c.wantLog && !strings.Contains(strings.ToLower(res.stderr), "pull") {
				t.Errorf("stderr %q does not say that nothing is pulled", res.stderr)
			}
		})
	}
}

// Criterion 7: the flag is refused with DEPLOY_STARTED_BY=automatic, and
// nothing is done.
func TestDeployerRefusesTheFlagWhenAutomatic(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	d.onHost(d.images[:]...)
	res := d.deployer([]string{"DEPLOY_STARTED_BY=automatic"}, "up", "check", "--images-on-host")
	if res.code == 0 {
		t.Fatalf("exit 0; stderr %q", res.stderr)
	}
	d.wantNothingDone(t)
	if n := d.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times", n)
	}
}

// Criterion 7, with criterion 10: with the flag, every image must be on the
// host already, or the deploy is refused naming each one missing.
func TestDeployerWithTheFlagNamesEveryMissingImage(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			d := newDeployerStage(t, wholeCommit, true)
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
	d := newDeployerStage(t, wholeCommit, true)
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

// Criteria 14, 22 and 26: the deployer's other commands do what the scripts do.
func TestDeployerCommandsReachTheirScripts(t *testing.T) {
	t.Parallel()
	t.Run("unlock removes a lock and says what", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		d.hold("check", "a killed deploy")
		res := d.deployer(nil, "unlock", "check")
		if res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if out := res.stdout + res.stderr; !strings.Contains(out, "a killed deploy") {
			t.Errorf("output %q does not say what was removed", out)
		}
		d.wantNoLock(t, "check")
	})
	t.Run("unlock with no lock", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		if res := d.deployer(nil, "unlock", "check"); res.code != 0 {
			t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
	})
	t.Run("values set and show", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		content := d.example()
		if res := d.runWith(nil, content, "deployer", "values", "check", "set"); res.code != 0 {
			t.Fatalf("set: exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if res := d.deployer(nil, "values", "check", "show"); res.code != 0 || res.stdout != content {
			t.Errorf("show: exit %d, stdout %q; want %q", res.code, res.stdout, content)
		}
	})
	t.Run("resume", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		d.eng.addService("nommie-check_backend")
		if res := d.deployer(nil, "resume", "check"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if got := d.eng.labels("nommie-check_backend"); fmt.Sprint(got) != "[nommie.started-by=automatic]" {
			t.Errorf("labels %v; want nommie.started-by=automatic", got)
		}
	})
	t.Run("resume with no stack", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		if res := d.deployer(nil, "resume", "check"); res.code != 1 {
			t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
		}
	})
}

// Criterion 4: a failing deploy makes the deployer fail.
func TestDeployerFailsWhenTheDeployFails(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	d.onHost(d.images[:]...)
	if res := d.deployer([]string{"DEPLOY_EXIT=1"}, "up", "check"); res.code == 0 {
		t.Error("exit 0 although the deploy failed")
	}
}
