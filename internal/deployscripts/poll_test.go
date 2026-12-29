package deployscripts_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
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
// lists the versions v2027.3.1 (built from commit1) and v2027.3.2-rc.1 (built
// from commit2), and the names latest and a commit.
type pollStage struct {
	*stage
	reg    *fakeRegistry
	prefix string // what deploy/registry holds, followed by /
	built  map[string]string
}

func newPollStage(t *testing.T) *pollStage {
	t.Helper()
	st := newStage(t)
	reg := newFakeRegistry(t)
	prefix := hostOf(reg.srv) + "/owner/"
	st.write("deploy/registry", strings.TrimSuffix(prefix, "/")+"\n", 0o644)
	p := &pollStage{stage: st, reg: reg, prefix: prefix, built: map[string]string{}}
	p.backend("run0", "automatic", 2)
	p.listing("v2027.3.1", "v2027.3.2-rc.1", "latest", "0123456789abcdef0123456789abcdef01234567")
	p.builtFrom("v2027.3.1", "commit1")
	p.builtFrom("v2027.3.2-rc.1", "commit2")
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

// forget makes the registry know no such image.
func (f *fakeRegistry) forget(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tags, name)
}

func (p *pollStage) builtFrom(version, commit string) {
	p.built[p.deployer(version)] = commit
	var pairs []string
	for image, c := range p.built {
		pairs = append(pairs, image+"="+c)
	}
	sort.Strings(pairs)
	p.eng.set("DOCKER_BUILT_FROM", strings.Join(pairs, " "))
}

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
	for _, want := range []string{"DEPLOY_STARTED_BY=automatic", "/var/run/docker.sock:/var/run/docker.sock"} {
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

// Criterion 9.
func TestPollNotDeployed(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.set("DOCKER_SERVICES", "kept")
	p.eng.removeService(plBackend)
	before := p.state()
	res := p.look("releases")
	p.wantNothing(t, before, res, "not deployed")
	if n := p.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times; want never", n)
	}
	if pulls := p.eng.calls("pull "); len(pulls) != 0 {
		t.Errorf("pulled %v", pulls)
	}
}

// Criterion 10.
func TestPollHeld(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.backend("run0", "manual", 1)
	before := p.state()
	res := p.look("releases")
	p.wantNothing(t, before, res, "held")
	if n := p.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times; want never", n)
	}
	if pulls := p.eng.calls("pull "); len(pulls) != 0 {
		t.Errorf("pulled %v", pulls)
	}
}

// Criterion 11.
func TestPollWhileADeployRuns(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addContainer(plContainer, container{Status: "running", Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
	before := p.state()
	res := p.look("releases")
	p.wantNothing(t, before, res, "still running")
	if c, ok := p.eng.containerOf(plContainer); !ok || c.Status != "running" {
		t.Errorf("container %+v (kept %v); want it left running", c, ok)
	}
}

// Criterion 12.
func TestPollWhileTheLockIsTaken(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addConfig(plLock, "a deploy of something")
	before := p.state()
	res := p.look("releases")
	p.wantNothing(t, before, res, "busy")
	if _, ok := p.eng.config(plLock); !ok {
		t.Error("the lock was removed")
	}
}

// Criterion 13: the word list-tags gave.
func TestPollWhenTheListCannotBeRead(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		word  string
		setup func(p *pollStage)
	}{
		"403":           {"denied", func(p *pollStage) { p.reg.failPage(1, 403) }},
		"401":           {"denied", func(p *pollStage) { p.reg.failPage(1, 401) }},
		"500":           {"unknown", func(p *pollStage) { p.reg.failPage(1, 500) }},
		"429":           {"unknown", func(p *pollStage) { p.reg.failPage(1, 429) }},
		"no connection": {"unknown", func(p *pollStage) { p.reg.srv.Close() }},
		"no such image": {"unknown", func(p *pollStage) { p.reg.setTags("owner/other", "x"); p.reg.forget(repoName) }},
		"a later page":  {"denied", func(p *pollStage) { p.reg.failPage(2, 403) }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := newPollStage(t)
			c.setup(p)
			before := p.state()
			res := p.look("releases", "LIST_TAGS_PAGE=2")
			p.wantNothing(t, before, res, c.word)
			if pulls := p.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulled %v", pulls)
			}
		})
	}
}

// Criterion 14.
func TestPollWithNoAcceptedVersion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, accepts string
		tags          []string
	}{
		{"nothing listed but other names", "releases", []string{"latest", "0123456789abcdef", "v2027.3"}},
		{"nothing listed but other names, candidates", "candidates", []string{"latest", "v2027.3"}},
		{"only candidates, releases", "releases", []string{"v2027.3.1-rc.1", "v2027.3.2-rc.2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newPollStage(t)
			p.listing(c.tags...)
			before := p.state()
			res := p.look(c.accepts)
			p.wantNothing(t, before, res, "no version")
			if pulls := p.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulled %v", pulls)
			}
		})
	}
}

// Criterion 15.
func TestPollAlreadyStarted(t *testing.T) {
	t.Parallel()
	for accepts, highest := range map[string]string{"releases": "v2027.3.1", "candidates": "v2027.3.2-rc.1"} {
		t.Run(accepts, func(t *testing.T) {
			p := newPollStage(t)
			p.eng.addConfig(plRecord, "2027-03-01T10:20:30Z "+highest+"\n")
			before := p.state()
			res := p.look(accepts)
			p.wantNothing(t, before, res, "already started", highest)
			if pulls := p.eng.calls("pull "); len(pulls) != 0 {
				t.Errorf("pulled %v", pulls)
			}
			if runs := p.eng.calls("run "); len(runs) != 0 {
				t.Errorf("ran %v", runs)
			}
		})
	}
}

// Criterion 16.
func TestPollWhenTheDeployerCannotBePulled(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addConfig(plRecord, plOld)
	p.eng.set("DOCKER_PULL_FAIL_FOR", p.deployer("v2027.3.1"))
	before := p.state()
	res := p.look("releases")
	p.wantNothing(t, before, res, "could not be pulled")
	if got, _ := p.eng.config(plRecord); got != plOld {
		t.Errorf("record %q; want it unchanged", got)
	}
	pulls := p.eng.calls("pull ")
	if len(pulls) == 0 || !strings.HasSuffix(pulls[0], p.deployer("v2027.3.1")) {
		t.Errorf("pulls %v; want the pull of %s", pulls, p.deployer("v2027.3.1"))
	}
}

// Criterion 17.
func TestPollWhenTheBackendRunsTheCommit(t *testing.T) {
	t.Parallel()
	for name, image := range map[string]string{
		"a tag":                "commit1",
		"a tag and its digest": "commit1@sha256:" + strings.Repeat("0", 64),
	} {
		t.Run(name, func(t *testing.T) {
			p := newPollStage(t)
			p.eng.addConfig(plRecord, plOld)
			p.eng.setService(plBackend, service{
				Image: p.prefix + "nommie-backend:" + image, Labels: []string{"nommie.started-by=automatic"}, Replicas: 2, Running: 2,
			})
			before := p.state()
			res := p.look("releases")
			p.wantNothing(t, before, res, "runs", "v2027.3.1")
			if got, _ := p.eng.config(plRecord); got != plOld {
				t.Errorf("record %q; want it unchanged", got)
			}
		})
	}
}

// Criterion 18: the deploy, and with what and in what order.
func TestPollStartsTheHighestVersion(t *testing.T) {
	t.Parallel()
	type before struct {
		name      string
		container *container
		record    string
	}
	cases := []before{
		{"no container before", nil, ""},
		{"an exited container, exit 0", &container{Status: "exited", Exit: 0, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}}, plOld},
		{"an exited container, exit 1", &container{Status: "exited", Exit: 1, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}}, plOld},
		{"a container never started", &container{Status: "created", Labels: []string{"nommie.automatic-deploy=v2027.2.1"}}, ""},
	}
	for _, replicas := range []int{1, 3} {
		for _, c := range cases {
			t.Run(fmt.Sprintf("%s, %d backends", c.name, replicas), func(t *testing.T) {
				p := newPollStage(t)
				p.backend("run0", "automatic", replicas)
				if c.container != nil {
					p.eng.addContainer(plContainer, *c.container)
				}
				if c.record != "" {
					p.eng.addConfig(plRecord, c.record)
				}
				res := p.look("releases")
				p.wantStarted(t, res, "v2027.3.1")
				if names := p.eng.configNames(); slices.Contains(names, plLock) {
					t.Errorf("configs %v hold a lock", names)
				}
			})
		}
	}
	t.Run("candidates", func(t *testing.T) {
		p := newPollStage(t)
		res := p.look("candidates")
		p.wantStarted(t, res, "v2027.3.2-rc.1")
	})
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

// Criterion 19: the record cannot be written.
func TestPollWhenTheRecordCannotBeWritten(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.set("DOCKER_FAIL", "config:create")
	res := p.look("releases")
	if res.stderr == "" {
		t.Error("nothing was logged")
	}
	if res.code != 0 {
		t.Errorf("exit %d; want 0", res.code)
	}
	if starts := p.eng.calls("start "); len(starts) != 0 {
		t.Errorf("started %v; want nothing", starts)
	}
	if c, ok := p.eng.containerOf(plContainer); ok {
		t.Errorf("container %+v kept; want it removed", c)
	}

	p.eng.set("DOCKER_FAIL", "")
	p.wantStarted(t, p.look("releases"), "v2027.3.1")
}

// Criteria 20 and 21: a version is started once, whatever the container's end;
// a higher one is started when it appears.
func TestPollStartsEachVersionOnce(t *testing.T) {
	t.Parallel()
	for _, exit := range []int{0, 1, 137} {
		t.Run(fmt.Sprintf("exit %d", exit), func(t *testing.T) {
			p := newPollStage(t)
			p.wantStarted(t, p.look("releases"), "v2027.3.1")

			c, _ := p.eng.containerOf(plContainer)
			c.Status, c.Exit = "exited", exit
			p.eng.addContainer(plContainer, c)
			before := p.state()
			res := p.look("releases")
			p.wantNothing(t, before, res, "already started", "v2027.3.1")

			// A higher version is then listed.
			p.listing("v2027.3.1", "v2027.3.2-rc.1", "v2027.4.1", "latest")
			p.builtFrom("v2027.4.1", "commit3")
			p.wantStarted(t, p.look("releases"), "v2027.4.1")
			if got := len(p.eng.calls("create ")); got != 2 {
				t.Errorf("%d containers created; want 2, one for each version", got)
			}
		})
	}
}

// Criterion 23.
func TestPollRefusesWhatItCannotWorkWith(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  []string
		args []string
	}{
		{"ACCEPTS unset", nil, []string{plEnv, "--once"}},
		{"ACCEPTS empty", []string{"ACCEPTS="}, []string{plEnv, "--once"}},
		{"ACCEPTS another word", []string{"ACCEPTS=all"}, []string{plEnv, "--once"}},
		{"ACCEPTS in capitals", []string{"ACCEPTS=Releases"}, []string{plEnv, "--once"}},
		{"ACCEPTS singular", []string{"ACCEPTS=release"}, []string{plEnv, "--once"}},
		{"ACCEPTS with a space", []string{"ACCEPTS=releases "}, []string{plEnv, "--once"}},
		{"the environment local, releases", []string{"ACCEPTS=releases"}, []string{"local", "--once"}},
		{"the environment local, candidates", []string{"ACCEPTS=candidates"}, []string{"local", "--once"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newPollStage(t)
			res := p.runWith(c.env, "", "poll", c.args...)
			if res.code != 2 {
				t.Errorf("exit %d, stderr %q; want 2", res.code, res.stderr)
			}
			if calls := p.eng.calls(""); len(calls) != 0 {
				t.Errorf("docker was asked %v before the refusal", calls)
			}
			if n := p.reg.asked(); n != 0 {
				t.Errorf("the registry was asked %d times", n)
			}
		})
	}
}

// background is a script started and left running.
type background struct {
	cmd    *exec.Cmd
	stderr string
	done   chan struct{}
}

// startPoll starts deploy/scripts/poll for the environment without --once. When
// the test ends, the script and every process it started are ended before the
// stage's folders are removed: one still running would write to them meanwhile.
//
// The script has a process group of its own, which is killed. That misses a
// command run through timeout, which moves to another group, so the script also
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
		cmd := exec.Command(filepath.Join(p.deploy, "scripts", "poll"), plEnv)
		cmd.Dir = p.root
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

// stop sends SIGTERM and reports how long the script took to end, with a limit.
func (b *background) stop(limit time.Duration) (time.Duration, bool) {
	begin := time.Now()
	_ = b.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-b.done:
		return time.Since(begin), true
	case <-time.After(limit):
		return limit, false
	}
}

// waitFor polls a condition until it holds or the limit passes. The loop
// scripts run in real time, and these are the tests that must watch it.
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

func (p *pollStage) backendListings() int {
	n := 0
	for _, c := range p.eng.calls("service ls") {
		if strings.Contains(c, plBackend) {
			n++
		}
	}
	return n
}

// Criterion 24: without --once the script looks again after POLL_INTERVAL.
func TestPollLoopLooksAgain(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.backend("run0", "manual", 1)
	b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1")
	if !waitFor(5*time.Second, func() bool { return p.backendListings() >= 2 }) {
		t.Fatalf("the backend service was asked about %d times in five seconds; want at least 2", p.backendListings())
	}
	if _, ended := b.stop(2 * time.Second); !ended {
		t.Error("the script did not end after SIGTERM")
	}
}

// Criterion 25: SIGTERM during the wait ends the script within two seconds,
// and nothing more is started.
func TestPollLoopStopsOnSIGTERMDuringTheWait(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	b := p.startPoll(t, "ACCEPTS=releases")
	if !waitFor(10*time.Second, func() bool { return len(p.eng.calls("start ")) >= 1 }) {
		t.Fatalf("no deploy was started; log %q", b.log())
	}
	before := p.state()
	took, ended := b.stop(2 * time.Second)
	if !ended {
		t.Fatalf("the script was still running %v after SIGTERM", took)
	}
	if after := p.state(); after != before {
		t.Errorf("state after the stop %+v; want %+v", after, before)
	}
}

// Criterion 26: a message only when what a look found changes.
func TestPollLoopLogsOnlyChanges(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.backend("run0", "manual", 1)
	b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1")
	if !waitFor(8*time.Second, func() bool { return p.backendListings() >= 3 }) {
		t.Fatalf("only %d looks in eight seconds", p.backendListings())
	}
	held := func() int {
		n := 0
		for _, line := range strings.Split(b.log(), "\n") {
			if strings.Contains(line, "held") {
				n++
			}
		}
		return n
	}
	if got := held(); got != 1 {
		t.Errorf("the log holds %d lines with held over three looks; want 1: %q", got, b.log())
	}

	// A change is logged: the hold is lifted and a deploy follows.
	p.backend("run0", "automatic", 1)
	if !waitFor(8*time.Second, func() bool { return len(p.eng.calls("start ")) >= 1 }) {
		t.Fatalf("no deploy was started after the hold was lifted; log %q", b.log())
	}
	if !waitFor(8*time.Second, func() bool { return strings.Contains(b.log(), "starting") }) {
		t.Errorf("the log %q does not say the deploy started", b.log())
	}
	if got := held(); got != 1 {
		t.Errorf("the log holds %d lines with held at the end; want 1", got)
	}
	if _, ended := b.stop(2 * time.Second); !ended {
		t.Error("the script did not end after SIGTERM")
	}
}
