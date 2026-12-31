package deployscripts_test

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	plEnv       = "staging"
	plBackend   = "nommie-staging_backend"
	plPoller    = "nommie-staging_poller"
	plRecord    = "nommie-staging_automatic-deploy"
	plContainer = "nommie-staging-automatic-deploy"
	plLock      = "nommie-staging_deploy-lock"
	plOld       = "2027-02-01T00:00:00Z v2027.2.1\n"
)

// pollStage is a stage whose registry file names a fake registry, whose
// backend service runs the commit run0 and is not held, and whose registry
// lists the versions v2027.3.1 and v2027.3.2-rc.1, and the names latest and a
// commit.
type pollStage struct {
	*stage
	reg    *fakeRegistry
	prefix string // what deploy/registry holds, followed by /
}

func newPollStage(t *testing.T) *pollStage {
	t.Helper()
	st := newStage(t)
	reg := newFakeRegistry(t)
	prefix := hostOf(reg.srv) + "/owner/"
	st.write("deploy/registry", strings.TrimSuffix(prefix, "/")+"\n", 0o644)
	p := &pollStage{stage: st, reg: reg, prefix: prefix}
	p.backend("run0", "automatic", 2)
	p.listing("v2027.3.1", "v2027.3.2-rc.1", "latest", "0123456789abcdef0123456789abcdef01234567")
	return p
}

func (p *pollStage) deployer(version string) string { return p.prefix + "nommie-deployer:" + version }

// backend keeps the backend service, running the commit; startedBy is the
// value of its label nommie.started-by, none when empty.
func (p *pollStage) backend(commit, startedBy string, replicas int) {
	p.tb.Helper()
	var labels []string
	if startedBy != "" {
		labels = []string{"nommie.started-by=" + startedBy}
	}
	p.eng.setService(plBackend, service{
		Image: p.prefix + "nommie-backend:" + commit, Labels: labels, Replicas: replicas, Running: replicas,
	})
}

func (p *pollStage) listing(tags ...string) { p.reg.setTags(repoName, tags...) }

func (p *pollStage) look(accepts string, extra ...string) result {
	p.tb.Helper()
	return p.runWith(append([]string{"ACCEPTS=" + accepts}, extra...), "", "poll", plEnv, "--once")
}

type pollState struct {
	record    string
	hasRecord bool
	creates   int
	starts    int
}

func (p *pollStage) state() pollState {
	record, ok := p.eng.config(plRecord)
	return pollState{record, ok, len(p.eng.calls("create ")), len(p.eng.calls("start "))}
}

// wantForbiddenNever checks criterion 22 against every call made so far.
func (p *pollStage) wantForbiddenNever(t *testing.T) {
	t.Helper()
	for _, line := range p.eng.calls("") {
		if strings.Contains(line, "--images-on-host") {
			t.Errorf("docker call %q passes --images-on-host", line)
		}
		if strings.HasPrefix(line, "service update") || strings.Contains(line, "--label-add") {
			t.Errorf("docker call %q writes the hold", line)
		}
		if strings.Contains(line, plLock) && !strings.HasPrefix(line, "config ls") {
			t.Errorf("docker call %q touches the lock", line)
		}
	}
	if got := p.eng.labels(plBackend); len(got) > 1 {
		t.Errorf("backend labels %v changed", got)
	}
}

// wantNothing checks a look that starts nothing: it exits 0, the record and
// the containers are as they were, and the log holds the phrases.
func (p *pollStage) wantNothing(t *testing.T, before pollState, res result, phrases ...string) {
	t.Helper()
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if after := p.state(); after != before {
		t.Errorf("state after the look %+v; want %+v: it started something", after, before)
	}
	for _, phrase := range phrases {
		if !strings.Contains(res.stderr, phrase) {
			t.Errorf("log %q does not hold %q", res.stderr, phrase)
		}
	}
	p.wantForbiddenNever(t)
}

// lastCall is the index of the last call that begins with prefix, or -1.
func lastCall(calls []string, prefix string) int {
	for i := len(calls) - 1; i >= 0; i-- {
		if strings.HasPrefix(calls[i], prefix) {
			return i
		}
	}
	return -1
}

var recordPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z) (\S+)\n$`)

// wantStarted checks criterion 18 for a look that deployed version.
func (p *pollStage) wantStarted(t *testing.T, res result, version string) {
	t.Helper()
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	for _, phrase := range []string{"starting", version} {
		if !strings.Contains(res.stderr, phrase) {
			t.Errorf("log %q does not hold %q", res.stderr, phrase)
		}
	}
	c, ok := p.eng.containerOf(plContainer)
	if !ok || c.Status != "running" {
		t.Fatalf("container %+v (kept %v); want it running", c, ok)
	}
	fields := strings.Fields(c.Args)
	if n := len(fields); n < 3 || !slices.Equal(fields[n-3:], []string{p.deployer(version), "up", plEnv}) {
		t.Errorf("created with %q; want it to end with the image %s and the command up %s", c.Args, p.deployer(version), plEnv)
	}
	if slices.Contains(fields, "--rm") {
		t.Errorf("created with %q; want no --rm", c.Args)
	}
	if strings.Contains(c.Args, "BACKEND_REPLICAS") {
		t.Errorf("created with %q; want no BACKEND_REPLICAS", c.Args)
	}
	for _, want := range []string{
		"DEPLOY_STARTED_BY=automatic", "/var/run/docker.sock:/var/run/docker.sock",
		"nommie.automatic-deploy=" + version, "max-size=10m", "never",
	} {
		if !slices.Contains(fields, want) {
			t.Errorf("created with %q; want %q among its arguments", c.Args, want)
		}
	}
	if slices.Contains(fields, "--name") && fields[slices.Index(fields, "--name")+1] != plContainer {
		t.Errorf("created with %q; want the name %s", c.Args, plContainer)
	}

	record, ok := p.eng.config(plRecord)
	m := recordPattern.FindStringSubmatch(record)
	if !ok || m == nil || m[2] != version {
		t.Fatalf("record %q (kept %v); want one line <UTC time> %s", record, ok, version)
	}
	at, err := time.Parse(time.RFC3339, m[1])
	if err != nil || time.Since(at).Abs() > 10*time.Minute {
		t.Errorf("record time %q (%v); want the UTC time of the look", m[1], err)
	}

	calls := p.eng.calls("")
	create := lastCall(calls, "create ")
	write := lastCall(calls, "config create "+plRecord)
	start := lastCall(calls, "start "+plContainer)
	if create < 0 || write <= create || start <= write {
		t.Errorf("create at %d, record at %d, start at %d; want in that order", create, write, start)
	}
	if rm := lastCall(calls, "rm "+plContainer); rm > create {
		t.Errorf("the old container was removed at %d, after the create at %d", rm, create)
	}
	p.wantForbiddenNever(t)
}

// The whole start: with what, and in what order.
func TestPollStartsTheHighestVersion(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addContainer(plContainer, container{Status: "exited", Exit: 1, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
	p.eng.addConfig(plRecord, plOld)
	p.wantStarted(t, p.look("releases"), "v2027.3.1")
}

// Criterion 19: the container cannot be created.
func TestPollWhenTheContainerCannotBeCreated(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addConfig(plRecord, plOld)
	p.eng.set("DOCKER_CREATE_FAIL", "1")
	before := p.state()
	res := p.look("releases")
	if res.stderr == "" {
		t.Error("nothing was logged")
	}
	if after := p.state(); after.record != before.record || after.starts != 0 {
		t.Errorf("state after %+v; want the record %q and nothing started", after, before.record)
	}
	if _, ok := p.eng.containerOf(plContainer); ok {
		t.Error("a container was kept")
	}
	if res.code != 0 {
		t.Errorf("exit %d; want 0", res.code)
	}

	// The next look tries again.
	p.eng.set("DOCKER_CREATE_FAIL", "")
	p.wantStarted(t, p.look("releases"), "v2027.3.1")
}

// background is a program started and left running.
type background struct {
	cmd    *exec.Cmd
	stderr string
	done   chan struct{}
}

// startPoll starts the program's poll for the environment without --once. When
// the test ends, the program and every process it started are ended before the
// stage's folders are removed: one still running would write to them meanwhile.
//
// The program has a process group of its own, which is killed. That misses the
// docker it runs, which has another group, so the program also
// inherits the write end of a pipe that nothing writes to. Whatever it starts
// inherits that end too, and the pipe closes once the last of them has ended.
// Waiting for the group to empty would not do: it also counts killed processes
// that process 1 has yet to collect.
func (p *pollStage) startPoll(t *testing.T, extra ...string) *background {
	t.Helper()
	dir := t.TempDir()
	stdout, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	stderr := filepath.Join(dir, "stderr")
	errFile, err := os.Create(stderr)
	if err != nil {
		t.Fatal(err)
	}
	alive, held, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := start(func() *exec.Cmd {
		cmd := exec.Command(filepath.Join(p.deploy, "deployer"), "poll", plEnv)
		cmd.Dir = p.deploy
		cmd.Env = p.env(extra...)
		cmd.Stdout, cmd.Stderr = stdout, errFile
		cmd.ExtraFiles = []*os.File{held}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		return cmd
	})
	// The test's own copy would keep the pipe open.
	_ = held.Close()
	if err != nil {
		t.Fatal(err)
	}
	b := &background{cmd: cmd, stderr: stderr, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(b.done)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = alive.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := alive.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
			t.Errorf("a process the poller started was still running 10s after the kill: %v", err)
		} else {
			<-b.done
		}
		_ = alive.Close()
		_ = stdout.Close()
		_ = errFile.Close()
	})
	return b
}

func (b *background) log() string {
	body, _ := os.ReadFile(b.stderr)
	return string(body)
}

// waitFor polls a condition until it holds or the limit passes. The
// program runs in real time, and these are the tests that must watch it.
func waitFor(limit time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}
