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
)

const nextVersion = "v2027.3.1"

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

// Criteria 3 and 4: for a public environment the deployer pulls the version's
// deployer from the registry in deploy/registry, then runs one container of it
// with `up <environment>`, the socket and the four variables that are set.
func TestDeployerUpWithAVersionHandsOver(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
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
		t.Errorf("deployed here: %q; want it left to the container", got)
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

// The deployer exits with the container's code.
func TestDeployerUpExitsWithTheContainersCode(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	if res := d.deployer([]string{"DOCKER_RUN_EXIT=7"}, "up", "check", nextVersion); res.code != 7 {
		t.Fatalf("exit %d, stderr %q; want the container's 7", res.code, res.stderr)
	}
}

// Criterion 3: the pull of a version's deployer fails: exit 1, the image
// named, no container started.
func TestDeployerUpWhenThePullFails(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	image := hostOf(d.reg.srv) + "/owner/nommie-deployer:" + nextVersion
	d.eng.set("DOCKER_PULL_FAIL_FOR", image)
	res := d.deployer(nil, "up", "check", nextVersion)
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if !strings.Contains(res.stderr, image) {
		t.Errorf("stderr %q does not name %s", res.stderr, image)
	}
	for _, verb := range []string{"run ", "create ", "start "} {
		if calls := d.eng.calls(verb); len(calls) != 0 {
			t.Errorf("a failed pull was followed by %v", calls)
		}
	}
	if d.deployed() != "" {
		t.Error("it deployed all the same")
	}
}

// Criterion 3: for local the image has no registry and nothing is pulled.
func TestDeployerUpForLocalHandsOverWithoutAPull(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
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
		t.Errorf("deployed here: %q", got)
	}
}

// Criterion 5: with --images-on-host nothing is pulled and the flag goes to the
// container.
func TestDeployerUpWithAVersionAndImagesOnHost(t *testing.T) {
	t.Parallel()
	const environment = "check"
	d := newDeployerStage(t, wholeCommit)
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
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := newDeployerStage(t, wholeCommit)
			d.eng.set("DOCKER_RUN_BLOCK", "1")
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			var out, errOut bytes.Buffer
			cmd, err := start(func() *exec.Cmd {
				cmd := exec.CommandContext(ctx, filepath.Join(d.deploy, "deployer"), "up", "check", nextVersion)
				cmd.Dir = d.deploy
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

// Criterion 7: started as nommie-deployer:<environment>, the deployer passes
// the version of the record when the record's tag is the commit it was built
// from, and none otherwise.
func TestDeployerUpUnderTheNameOfTheEnvironment(t *testing.T) {
	t.Parallel()
	const at = "2027-03-01T10:20:30Z"
	cases := []struct {
		name string
		// record is the stored line, or none when no config is stored.
		record string
		want   string
	}{
		{"a record of this commit", at + " v2027.3.1 " + wholeCommit, "v2027.3.1"},
		{"a record of another commit", at + " v2027.3.1 " + strings.Repeat("a", 40), "none"},
		{"no record", "", "none"},
	}
	const environment = "check"
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDeployerStage(t, wholeCommit)
			d.readyToDeploy()
			d.eng.set("DOCKER_SELF_IMAGE", "nommie-deployer:"+environment)
			if c.record != "" {
				d.eng.addConfig(fmt.Sprintf(deployedOf, environment), c.record+"\n")
			}
			res := d.deployer([]string{"HOSTNAME=0123abcd4567", "DEPLOY_VERSION=v2020.1.1"}, "up", environment)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got, want := d.deployed(), "succeeded, started by manual, tag "+wholeCommit+", version "+c.want+"\n"; got != want {
				t.Errorf("deployed %q; want %q", got, want)
			}
		})
	}
}
