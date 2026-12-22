package deployscripts_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"pgregory.net/rapid"
)

const nextVersion = "v2027.3.1"

// stubDown stands for deploy/scripts/down: it says how it was called.
const stubDown = `#!/usr/bin/env bash
echo "down $*" >> "$DEPLOY_MARKER"
exit "${DEPLOY_EXIT:-0}"
`

// handOverVariables are the variables the deployer passes on to the container
// it hands over to.
var handOverVariables = []string{"BACKEND_REPLICAS", "DEPLOY_STARTED_BY", "REGISTRY_USER", "REGISTRY_PASSWORD"}

// containerCall is the one `docker run` call a hand-over made, as its words.
func (d *deployerStage) containerCall(tb testing.TB, which int) []string {
	tb.Helper()
	runs := d.eng.calls("run ")
	if which < 0 || which >= len(runs) {
		tb.Fatalf("docker run calls %v; want a call numbered %d", runs, which)
	}
	return strings.Fields(runs[which])
}

// passedByName lists the names given with -e in a docker run call, sorted.
func passedByName(call []string) []string {
	var out []string
	for i, word := range call {
		if word == "-e" && i+1 < len(call) {
			name, _, _ := strings.Cut(call[i+1], "=")
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// afterImage lists the words of a docker run call after the image.
func afterImage(tb testing.TB, call []string, image string) []string {
	tb.Helper()
	i := slices.Index(call, image)
	if i < 0 {
		tb.Fatalf("docker run call %q does not hold the image %s", call, image)
	}
	return call[i+1:]
}

// wantNoDocker fails when any docker command was run.
func (d *deployerStage) wantNoDocker(t *testing.T) {
	t.Helper()
	if calls := d.eng.calls(""); len(calls) != 0 {
		t.Errorf("docker commands %v; want none", calls)
	}
}

// Criterion 1: deploy is an unknown command.
func TestDeployerDeployIsAnUnknownCommand(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	d.onHost(d.images[:]...)
	for _, args := range [][]string{
		{"deploy", "check"},
		{"deploy", "check", nextVersion},
		{"deploy", "check", "--images-on-host"},
		{"deploy"},
	} {
		res := d.deployer(nil, args...)
		if res.code != 2 {
			t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
		}
	}
	d.wantNothingDone(t)
	d.wantNoDocker(t)
}

// Criterion 2: a version that is not a version name is refused before any
// Docker command.
func TestDeployerUpRefusesAnInvalidVersion(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	for _, bogus := range []string{
		"latest", "main", "v2027.3", "2027.3.1", "V2027.3.1", "v2027.3.0", "v2027.03.1", "v2027.13.1",
		"v2027.3.1-rc", "v2027.3.1-beta.1", "v2027.3.1-rc.0", wholeCommit, dirtyTag, "v2027.3.1 ",
	} {
		for _, environment := range environments {
			for _, flags := range [][]string{nil, {"--images-on-host"}} {
				args := append([]string{"up", environment, bogus}, flags...)
				res := d.deployer(nil, args...)
				if res.code != 2 {
					t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
				}
			}
		}
	}
	d.wantNoDocker(t)
	d.wantNothingDone(t)
	if n := d.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times; want never", n)
	}
}

// Criteria 3 and 4: for a public environment the deployer pulls the version's
// deployer from the registry in deploy/registry, then runs one container of it
// with `up <environment>`, the socket and the four variables that are set.
func TestDeployerUpWithAVersionHandsOver(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	// A registry other than the stage's usual one shows where the name is read.
	d.write("deploy/registry", "registry.other.invalid/team\n", 0o644)
	image := "registry.other.invalid/team/nommie-deployer:" + nextVersion
	res := d.deployer([]string{
		"BACKEND_REPLICAS=3", "DEPLOY_STARTED_BY=manual", "REGISTRY_USER=someone", "REGISTRY_PASSWORD=secret",
		"POLL_INTERVAL=7", "ACCEPTS=candidates", "IMAGE_TAG=other", "DEPLOY_VERSION=v2020.1.1", "SITE_HOST=h.example",
	}, "up", "check", nextVersion)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	pulls := d.eng.calls("pull ")
	if len(pulls) != 1 || !strings.HasSuffix(pulls[0], " "+image) {
		t.Fatalf("pulls %v; want one, of %s", pulls, image)
	}
	if runs := d.eng.calls("run "); len(runs) != 1 {
		t.Fatalf("docker run calls %v; want one", runs)
	}
	all := d.eng.calls("")
	pull, run := indexWithPrefix(all, "pull "), indexWithPrefix(all, "run ")
	if pull < 0 || run < pull {
		t.Errorf("pull at %d, run at %d; want the pull first", pull, run)
	}
	call := d.containerCall(t, 0)
	if !slices.Contains(call, "--rm") {
		t.Errorf("run %q; want --rm", call)
	}
	if i := slices.Index(call, "--pull"); i < 0 || i+1 >= len(call) || call[i+1] != "never" {
		t.Errorf("run %q; want --pull never", call)
	}
	if !strings.Contains(strings.Join(call, " "), "/var/run/docker.sock") {
		t.Errorf("run %q; want the host's Docker socket mounted", call)
	}
	if got, want := passedByName(call), []string{"BACKEND_REPLICAS", "DEPLOY_STARTED_BY", "REGISTRY_PASSWORD", "REGISTRY_USER"}; !slices.Equal(got, want) {
		t.Errorf("run %q passes %v with -e; want %v", call, got, want)
	}
	if got, want := afterImage(t, call, image), []string{"up", "check"}; !slices.Equal(got, want) {
		t.Errorf("run %q: arguments %v; want %v", call, got, want)
	}
	if got := d.deployed(); got != "" {
		t.Errorf("deploy/scripts/deploy ran as %q; want it left to the container", got)
	}
	if calls := d.eng.calls("config"); len(calls) != 0 {
		t.Errorf("docker config commands %v; want no lock taken", calls)
	}
}

func indexWithPrefix(calls []string, prefix string) int {
	for i, call := range calls {
		if strings.HasPrefix(call, prefix) {
			return i
		}
	}
	return -1
}

// Criterion 4, for any subset of the four variables set to any values: each
// that is set is passed with -e, and no other variable is.
func TestDeployerUpPassesOnTheVariablesThatAreSet(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	rapid.Check(t, func(rt *rapid.T) {
		var extra, want []string
		for _, name := range handOverVariables {
			if rapid.Bool().Draw(rt, name+" set") {
				value := rapid.StringMatching(`[A-Za-z0-9]{1,8}`).Draw(rt, name+" value")
				if name == "DEPLOY_STARTED_BY" {
					value = rapid.SampledFrom([]string{"manual", "automatic"}).Draw(rt, name+" value")
				}
				extra = append(extra, name+"="+value)
				want = append(want, name)
			}
		}
		// Variables the deployer reads for other commands, or at all, are not
		// handed on.
		extra = append(extra, "POLL_INTERVAL=9", "ACCEPTS=releases", "ROLLBACK_TIMEOUT=5", "LOCK_ID=abc", "DOCKER_HOST=tcp://nowhere")
		slices.Sort(want)
		before := len(d.eng.calls("run "))
		res := d.deployer(extra, "up", "check", nextVersion)
		if res.code != 0 {
			rt.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		runs := d.eng.calls("run ")
		if len(runs) != before+1 {
			rt.Fatalf("docker run calls %v; want one more", runs)
		}
		call := strings.Fields(runs[before])
		if got := passedByName(call); !slices.Equal(got, want) {
			rt.Fatalf("run %q passes %v with -e; want %v", call, got, want)
		}
	})
}

// Criterion 4, for any exit code: the deployer exits with the container's.
func TestDeployerUpExitsWithTheContainersCode(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	rapid.Check(t, func(rt *rapid.T) {
		code := rapid.IntRange(0, 255).Draw(rt, "exit code")
		res := d.deployer([]string{fmt.Sprintf("DOCKER_RUN_EXIT=%d", code)}, "up", "check", nextVersion)
		if res.code != code {
			rt.Fatalf("exit %d, stderr %q; want the container's %d", res.code, res.stderr, code)
		}
	})
}

// Criterion 3: the pull of a version's deployer fails: exit 1, the image
// named, no container started.
func TestDeployerUpWhenThePullFails(t *testing.T) {
	t.Parallel()
	image := func(d *deployerStage) string { return hostOf(d.reg.srv) + "/owner/nommie-deployer:" + nextVersion }
	for name, fail := range map[string]func(d *deployerStage){
		"that image alone": func(d *deployerStage) { d.eng.set("DOCKER_PULL_FAIL_FOR", image(d)) },
		"every pull":       func(d *deployerStage) { d.eng.set("DOCKER_PULL_FAIL", "1") },
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeployerStage(t, wholeCommit, false)
			fail(d)
			res := d.deployer(nil, "up", "check", nextVersion)
			if res.code != 1 {
				t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			if !strings.Contains(res.stderr, image(d)) {
				t.Errorf("stderr %q does not name %s", res.stderr, image(d))
			}
			for _, verb := range []string{"run ", "create ", "start "} {
				if calls := d.eng.calls(verb); len(calls) != 0 {
					t.Errorf("a failed pull was followed by %v", calls)
				}
			}
			if d.deployed() != "" {
				t.Error("deploy/scripts/deploy ran")
			}
		})
	}
}

// Criterion 3: for local the image has no registry and nothing is pulled.
func TestDeployerUpForLocalHandsOverWithoutAPull(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	res := d.deployer(nil, "up", "local", nextVersion)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if pulls := d.eng.calls("pull "); len(pulls) != 0 {
		t.Errorf("pulls %v; want none", pulls)
	}
	if n := d.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times; want never", n)
	}
	if runs := d.eng.calls("run "); len(runs) != 1 {
		t.Fatalf("docker run calls %v; want one", runs)
	}
	call := d.containerCall(t, 0)
	if got, want := afterImage(t, call, "nommie-deployer:"+nextVersion), []string{"up", "local"}; !slices.Equal(got, want) {
		t.Errorf("run %q: arguments %v; want %v", call, got, want)
	}
	if got := d.deployed(); got != "" {
		t.Errorf("deploy/scripts/deploy ran as %q", got)
	}
}

// Criterion 5: with --images-on-host nothing is pulled and the flag goes to the
// container.
func TestDeployerUpWithAVersionAndImagesOnHost(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			d := newDeployerStage(t, wholeCommit, false)
			res := d.deployer([]string{"DEPLOY_STARTED_BY=manual"}, "up", environment, nextVersion, "--images-on-host")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if pulls := d.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulls %v; want none", pulls)
			}
			if n := d.reg.asked(); n != 0 {
				t.Errorf("the registry was asked %d times; want never", n)
			}
			if runs := d.eng.calls("run "); len(runs) != 1 {
				t.Fatalf("docker run calls %v; want one", runs)
			}
			call := d.containerCall(t, 0)
			i := slices.Index(call, "up")
			if i < 0 || i+2 >= len(call) || call[i+1] != environment || !slices.Contains(call[i+2:], "--images-on-host") {
				t.Errorf("run %q; want up %s and --images-on-host after the image", call, environment)
			}
		})
	}
	t.Run("a deploy by the poller is refused", func(t *testing.T) {
		d := newDeployerStage(t, wholeCommit, false)
		res := d.deployer([]string{"DEPLOY_STARTED_BY=automatic"}, "up", "check", nextVersion, "--images-on-host")
		if res.code != 2 {
			t.Errorf("exit %d, stderr %q; want 2", res.code, res.stderr)
		}
		d.wantNoDocker(t)
	})
}

// Criterion 6: a TERM or INT that reaches the deployer while the container
// runs is sent to the container as the same signal, and the deployer exits
// with the container's code. The stand-in container ends with 130 for INT and
// 143 for TERM only when it is sent that signal.
func TestDeployerUpSendsASignalToTheContainer(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		sig  syscall.Signal
		name string
		code int
	}{
		{syscall.SIGINT, "INT", 130},
		{syscall.SIGTERM, "TERM", 143},
	} {
		for _, environment := range environments {
			t.Run(c.name+" for "+environment, func(t *testing.T) {
				t.Parallel()
				d := newDeployerStage(t, wholeCommit, false)
				d.eng.set("DOCKER_RUN_BLOCK", "1")
				ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
				defer cancel()
				var out, errOut bytes.Buffer
				cmd, err := start(func() *exec.Cmd {
					cmd := exec.CommandContext(ctx, filepath.Join(d.deploy, "scripts", "deployer"), "up", environment, nextVersion)
					cmd.Dir = d.root
					cmd.Env = d.env()
					cmd.Stdout, cmd.Stderr = &out, &errOut
					cmd.WaitDelay = 2 * time.Second
					return cmd
				})
				if err != nil {
					t.Fatal(err)
				}
				ended := make(chan error, 1)
				go func() { ended <- cmd.Wait() }()

				// The container runs once its marker exists.
				tick := time.NewTicker(10 * time.Millisecond)
				defer tick.Stop()
			waiting:
				for {
					select {
					case err := <-ended:
						t.Fatalf("the deployer ended before the container ran: %v\n%s", err, errOut.String())
					case <-ctx.Done():
						t.Fatalf("the container never ran\n%s", errOut.String())
					case <-tick.C:
						if marks, _ := filepath.Glob(filepath.Join(d.eng.state, "run.*.running")); len(marks) > 0 {
							break waiting
						}
					}
				}
				if err := cmd.Process.Signal(c.sig); err != nil {
					t.Fatal(err)
				}
				var err2 error
				select {
				case err2 = <-ended:
				case <-ctx.Done():
					t.Fatalf("the deployer did not end after %s\n%s", c.name, errOut.String())
				}
				code := 0
				var exit *exec.ExitError
				if err2 != nil {
					if !errors.As(err2, &exit) {
						t.Fatalf("waiting for the deployer: %v", err2)
					}
					code = exit.ExitCode()
				}
				if code != c.code {
					t.Errorf("exit %d, stderr %q; want %d, the container's after %s", code, errOut.String(), c.code, c.name)
				}
				if kills := d.eng.calls("kill "); len(kills) == 0 {
					t.Error("no docker kill was run")
				}
			})
		}
	}
}

// Criterion 7: started as nommie-deployer:<environment>, the deployer passes
// the version of the record when the record's tag is the commit it was built
// from, and none otherwise.
func TestDeployerUpUnderTheNameOfTheEnvironment(t *testing.T) {
	t.Parallel()
	const at = "2027-03-01T10:20:30Z"
	other := func(environment string) string {
		if environment == "other" {
			return "another"
		}
		return "other"
	}
	cases := []struct {
		name string
		ref  func(environment string) string
		// record is the stored line, or none when no config is stored.
		record string
		want   string
		fail   string
	}{
		{"a record of this commit", func(e string) string { return "nommie-deployer:" + e }, at + " v2027.3.1 " + wholeCommit, "v2027.3.1", ""},
		{"a record of a candidate", func(e string) string { return "nommie-deployer:" + e }, at + " v2027.3.1-rc.2 " + wholeCommit, "v2027.3.1-rc.2", ""},
		{"a record that says none", func(e string) string { return "nommie-deployer:" + e }, at + " none " + wholeCommit, "none", ""},
		{"a record that says unknown", func(e string) string { return "nommie-deployer:" + e }, at + " unknown " + wholeCommit, "unknown", ""},
		{"a record of another commit", func(e string) string { return "nommie-deployer:" + e }, at + " v2027.3.1 " + strings.Repeat("a", 40), "none", ""},
		{"no record", func(e string) string { return "nommie-deployer:" + e }, "", "none", ""},
		{"the name of another environment", func(e string) string { return "nommie-deployer:" + other(e) }, at + " v2027.3.1 " + wholeCommit, "none", ""},
		{"the name under a registry", func(e string) string { return "registry.example/owner/nommie-deployer:" + e }, at + " v2027.3.1 " + wholeCommit, "none", ""},
		{"Docker cannot say", func(e string) string { return "nommie-deployer:" + e }, at + " v2027.3.1 " + wholeCommit, "unknown", "config:ls"},
	}
	for _, environment := range environments {
		for _, c := range cases {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				d := newDeployerStage(t, wholeCommit, false)
				d.write("deploy/scripts/deploy", stubDeployVersion, 0o755)
				d.onHost(d.images[:]...)
				d.eng.set("DOCKER_SELF_IMAGE", c.ref(environment))
				if c.record != "" {
					d.eng.addConfig(fmt.Sprintf(deployedOf, environment), c.record+"\n")
				}
				if c.fail != "" {
					d.eng.set("DOCKER_FAIL", c.fail)
				}
				res := d.deployer([]string{"HOSTNAME=0123abcd4567", "DEPLOY_VERSION=v2020.1.1"}, "up", environment)
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if got, want := d.deployed(), "version="+c.want+"\n"; got != want {
					t.Errorf("deploy ran as %q; want %q", got, want)
				}
			})
		}
	}
}

// Criterion 8: down runs deploy/scripts/down and exits with its code.
func TestDeployerDownRunsTheDownScript(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	d.write("deploy/scripts/down", stubDown, 0o755)
	for _, code := range []int{0, 1, 5} {
		before := d.deployed()
		res := d.deployer([]string{fmt.Sprintf("DEPLOY_EXIT=%d", code)}, "down", "check")
		if res.code != code {
			t.Errorf("exit %d, stderr %q; want %d", res.code, res.stderr, code)
		}
		if got, want := d.deployed(), before+"down check\n"; got != want {
			t.Errorf("down ran as %q; want %q", got, want)
		}
	}
}
