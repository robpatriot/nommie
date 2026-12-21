package deployscripts_test

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stubCommand stands for deploy/scripts/poll and deploy/scripts/status: it
// says how it was called and what its process id is.
const stubCommand = `#!/usr/bin/env bash
echo "$(basename "$0") $*"
echo "pid $$"
exit "${STUB_EXIT:-0}"
`

// ran is a deployer run that tells its process id.
type ran struct {
	pid    int
	code   int
	stdout string
}

func (d *deployerStage) ranDeployer(extra []string, args ...string) ran {
	d.tb.Helper()
	var out bytes.Buffer
	cmd, err := start(func() *exec.Cmd {
		cmd := exec.Command(filepath.Join(d.deploy, "scripts", "deployer"), args...)
		cmd.Dir = d.root
		cmd.Env = d.env(extra...)
		cmd.Stdout = &out
		return cmd
	})
	if err != nil {
		d.tb.Fatal(err)
	}
	err = cmd.Wait()
	r := ran{pid: cmd.Process.Pid, stdout: out.String()}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		r.code = exit.ExitCode()
	} else if err != nil {
		d.tb.Fatal(err)
	}
	return r
}

// Criterion 31: poll and status run their scripts, each by exec.
func TestDeployerRunsPollAndStatusByExec(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	d.write("deploy/scripts/poll", stubCommand, 0o755)
	d.write("deploy/scripts/status", stubCommand, 0o755)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"poll", "staging"}, "poll staging"},
		{[]string{"poll", "staging", "--once"}, "poll staging --once"},
		{[]string{"status", "staging"}, "status staging"},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			r := d.ranDeployer(nil, c.args...)
			if r.code != 0 {
				t.Fatalf("exit %d, stdout %q; want 0", r.code, r.stdout)
			}
			first, rest, _ := strings.Cut(r.stdout, "\n")
			if first != c.want {
				t.Errorf("the script ran as %q; want %q", first, c.want)
			}
			if want := fmt.Sprintf("pid %d\n", r.pid); rest != want {
				t.Errorf("the script's process is %q; want %q: the deployer's own process, by exec", rest, want)
			}
			if r := d.ranDeployer([]string{"STUB_EXIT=7"}, c.args...); r.code != 7 {
				t.Errorf("exit %d; want the script's 7", r.code)
			}
		})
	}
}

func TestDeployerPollAndStatusUsage(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	d.write("deploy/scripts/poll", stubCommand, 0o755)
	d.write("deploy/scripts/status", stubCommand, 0o755)
	for _, args := range [][]string{
		{"poll"}, {"status"}, {"poll", "a", "b"}, {"status", "a", "b"}, {"status", "staging", "--once"},
		{"deploy", "check", "--once"}, {"resume", "check", "--once"}, {"poll", "staging", "--frobnicate"},
	} {
		r := d.ranDeployer(nil, args...)
		if r.code != 2 || r.stdout != "" {
			t.Errorf("args %q: exit %d, stdout %q; want 2 and no script run", args, r.code, r.stdout)
		}
	}
}

// Criterion 31: --help lists both.
func TestDeployerHelpListsPollAndStatus(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	res := d.deployer(nil, "--help")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	for _, want := range []string{"poll", "status", "--once"} {
		if !strings.Contains(res.stdout+res.stderr, want) {
			t.Errorf("the help %q does not mention %q", res.stdout+res.stderr, want)
		}
	}
}

// Criterion 31, with the real scripts: status of an environment through the
// deployer, and poll --once of an environment with no backend.
func TestDeployerReachesTheRealPollAndStatus(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit, false)
	d.eng.set("DOCKER_SERVICES", "kept")
	res := d.deployer(nil, "status", "staging")
	if res.code != 0 || !strings.HasPrefix(res.stdout, "environment: staging\nrunning: nothing\n") {
		t.Errorf("status: exit %d, stdout %q, stderr %q", res.code, res.stdout, res.stderr)
	}
	res = d.deployer([]string{"ACCEPTS=releases"}, "poll", "staging", "--once")
	if res.code != 0 || !strings.Contains(res.stderr, "not deployed") {
		t.Errorf("poll --once: exit %d, stderr %q; want 0 and a look that says not deployed", res.code, res.stderr)
	}
}
