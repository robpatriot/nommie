package deployscripts_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type result struct {
	code           int
	stdout, stderr string
}

// start starts the command that newCmd builds. The tests run in parallel and
// write the scripts they run: a program forked by another test while a
// script is open for writing holds it open until its own exec, and starting
// the script meanwhile fails with ETXTBSY. A start that fails ran nothing, so
// it is tried again with a command built afresh.
func start(newCmd func() *exec.Cmd) (*exec.Cmd, error) {
	for attempt := 0; ; attempt++ {
		cmd := newCmd()
		err := cmd.Start()
		if !errors.Is(err, syscall.ETXTBSY) || attempt == 20 {
			return cmd, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// run starts a program and reports how it ended. It never fails the test, so
// that property tests (whose T is not a testing.TB) can use it too. A program
// that cannot start has code -1.
func run(dir string, env []string, stdin, name string, args ...string) result {
	var out, errOut bytes.Buffer
	cmd, err := start(func() *exec.Cmd {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = env
		cmd.Stdin = strings.NewReader(stdin)
		cmd.Stdout = &out
		cmd.Stderr = &errOut
		return cmd
	})
	if err == nil {
		err = cmd.Wait()
	}
	res := result{stdout: out.String(), stderr: errOut.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		res.code = exit.ExitCode()
	default:
		res.code = -1
		res.stderr += err.Error()
	}
	return res
}

// baseEnv isolates git and the scripts from the user's own configuration.
func baseEnv(home string, extra ...string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"LANG=C",
		// Under the race detector a program sleeps a second as it ends, and the
		// scripts start the deployer's many times.
		"GORACE=atexit_sleep_ms=0",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
	}
	return append(env, extra...)
}

// installScript copies a script of deploy/scripts/ into dir/deploy/scripts.
// It reads the file itself, so that Go's test cache sees a change to the
// script.
func installScript(tb testing.TB, dir, name string) string {
	tb.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "scripts", name))
	if err != nil {
		tb.Fatal(err)
	}
	folder := filepath.Join(dir, "deploy", "scripts")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		tb.Fatal(err)
	}
	path := filepath.Join(folder, name)
	if err := os.WriteFile(path, body, 0o755); err != nil {
		tb.Fatal(err)
	}
	return path
}

// installProgram puts the deployer's program at dir/deploy/deployer, where its
// image holds it: the test binary itself, which TestMain makes the program when
// it is started under that name.
func installProgram(tb testing.TB, dir string) string {
	tb.Helper()
	path := filepath.Join(dir, "deploy", "deployer")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.Symlink(testBinary(tb), path); err != nil {
		tb.Fatal(err)
	}
	return path
}

func testBinary(tb testing.TB) string {
	tb.Helper()
	path, err := os.Executable()
	if err != nil {
		tb.Fatal(err)
	}
	return path
}

// installGo puts a stand-in for go in bin that knows `go tool deployer` alone,
// which the scripts of scripts/ ask, and runs the program in the caller's
// folder.
func installGo(tb testing.TB, bin string) {
	tb.Helper()
	body := "#!/bin/bash\n" + goToolDeployer(tb) + "echo \"unexpected: go $*\" >&2\nexit 64\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(body), 0o755); err != nil {
		tb.Fatal(err)
	}
}

// environWithGo is the test's own environment with that stand-in first on PATH,
// for a script that needs the real tools beside it.
func environWithGo(tb testing.TB) []string {
	tb.Helper()
	bin := tb.TempDir()
	installGo(tb, bin)
	return append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "GORACE=atexit_sleep_ms=0")
}

// goToolDeployer is the part of a stand-in for go, in bash, that answers `go
// tool deployer`.
func goToolDeployer(tb testing.TB) string {
	tb.Helper()
	return "if [ \"$1 $2\" = 'tool deployer' ]; then shift 2; exec -a deployer '" + testBinary(tb) + "' \"$@\"; fi\n"
}

// repo is a temporary git repository on branch main with a bare origin.
type repo struct {
	tb      testing.TB
	dir     string
	origin  string
	tmp     string // the scripts' TMPDIR
	home    string
	extra   []string
	eng     *engine // the stand-in for docker, when a test has one
	counter int
}

func newRepo(tb testing.TB) *repo {
	tb.Helper()
	root := tb.TempDir()
	r := &repo{
		tb:     tb,
		dir:    filepath.Join(root, "repo"),
		origin: filepath.Join(root, "origin.git"),
		tmp:    filepath.Join(root, "tmp"),
		home:   filepath.Join(root, "home"),
	}
	for _, d := range []string{r.dir, r.origin, r.tmp, r.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			tb.Fatal(err)
		}
	}
	r.git(r.origin, "init", "--quiet", "--bare", "-b", "main")
	r.git(r.dir, "init", "--quiet", "-b", "main")
	r.git(r.dir, "remote", "add", "origin", r.origin)
	return r
}

func (r *repo) env() []string {
	env := append([]string{"TMPDIR=" + r.tmp}, r.extra...)
	if r.eng != nil {
		env = append(env, r.eng.env()...)
	}
	return baseEnv(r.home, env...)
}

// git runs git in dir and returns its trimmed output.
func (r *repo) git(dir string, args ...string) string {
	r.tb.Helper()
	res := run(dir, r.env(), "", "git", args...)
	if res.code != 0 {
		r.tb.Fatalf("git %v: exit %d: %s", args, res.code, res.stderr)
	}
	return strings.TrimSpace(res.stdout)
}

// commit adds an empty commit to the current branch and returns its id.
func (r *repo) commit() string {
	r.tb.Helper()
	r.counter++
	r.git(r.dir, "commit", "--quiet", "--allow-empty", "-m", "commit "+string(rune('a'+r.counter)))
	return r.git(r.dir, "rev-parse", "HEAD")
}

func (r *repo) pushMain() { r.tb.Helper(); r.git(r.dir, "push", "--quiet", "origin", "main") }

func (r *repo) tag(name, commit string) { r.tb.Helper(); r.git(r.dir, "tag", name, commit) }

func (r *repo) pushTag(name string) {
	r.tb.Helper()
	r.git(r.dir, "push", "--quiet", "origin", "refs/tags/"+name)
}
