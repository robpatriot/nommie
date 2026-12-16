package deployscripts_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
)

const version = "v2027.3.1"

// Every case here is one the script refuses before it builds. The repository
// never holds scripts/build-images, so a case that went past the gate would
// fail at the build, not start Docker. None of these tests runs in parallel:
// each repository has an environment of its own, so that its lock file, which
// is machine-wide, never meets another run's.

func deployRepo(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	r.name = fmt.Sprintf("check-%x", rand.Uint64())
	t.Cleanup(func() { _ = os.Remove("/tmp/nommie-" + r.name + ".lock") })
	installScript(t, r.dir, "deploy-version")
	installScript(t, r.dir, "ci-verdict")
	if err := os.WriteFile(r.dir+"/deploy/"+r.name+".env", []byte("SOMETHING=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.commit()
	r.pushMain()
	return r
}

// released is a repository whose tip of main on origin is tagged version on
// origin, with origin given a GitHub address.
func released(t *testing.T) (r *repo, commit string) {
	t.Helper()
	r = deployRepo(t)
	commit = r.commit()
	r.pushMain()
	r.tag(version, commit)
	r.pushTag(version)
	r.asGitHub()
	return r, commit
}

func deployVersion(r *repo, args ...string) result {
	return run(r.dir, r.env(), "", r.dir+"/deploy/deploy-version", args...)
}

func wantRefusal(t *testing.T, res result, code int, mentions ...string) {
	t.Helper()
	if res.code != code {
		t.Fatalf("exit %d, stderr %q; want %d", res.code, res.stderr, code)
	}
	for _, m := range mentions {
		if !strings.Contains(res.stderr, m) {
			t.Errorf("stderr %q does not mention %q", res.stderr, m)
		}
	}
}

func wantEmptyTmp(t *testing.T, r *repo) {
	t.Helper()
	entries, err := os.ReadDir(r.tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("temporary folder left behind: %v", entries)
	}
}

// Criterion 8.
func TestDeployVersionUsageErrors(t *testing.T) {
	r := deployRepo(t)
	t.Run("number of arguments", func(t *testing.T) {
		for _, args := range [][]string{
			nil,
			{r.name},
			{r.name, version, "extra"},
			{"--ci-unreachable", r.name},
			{"--ci-unreachable"},
		} {
			wantRefusal(t, deployVersion(r, args...), 2)
		}
	})
	t.Run("no file of values", func(t *testing.T) {
		wantRefusal(t, deployVersion(r, "nosuch", version), 2, "nosuch")
	})
	t.Run("bad versions", func(t *testing.T) {
		for _, v := range []string{
			"2027.3.1", "v2027.03.1", "v2027.13.1", "v2027.3.0", "v2027.3",
			"v2027.3.1-rc", "v2027.3.1-beta.1", "main", "v2027.0.1", "v027.3.1",
			"v2027.3.01", "v2027.3.1-rc.0", "v2027.3.1-rc.01", "",
		} {
			wantRefusal(t, deployVersion(r, r.name, v), 2)
		}
		wantRefusal(t, deployVersion(r, r.name, "v2027.13.1"), 2, "v2027.13.1")
	})
	t.Run("good versions pass the form check", func(t *testing.T) {
		// Neither tag exists, so they stop later, at exit 1.
		for _, v := range []string{"v2027.3.1", "v2027.12.10-rc.2", "v2027.1.1", "v2027.12.1-rc.10"} {
			wantRefusal(t, deployVersion(r, r.name, v), 1, v)
		}
	})
	t.Run("local needs no file of values", func(t *testing.T) {
		// Fails on the version, which comes after the file check, not on the file.
		res := deployVersion(r, "local", "bad")
		wantRefusal(t, res, 2, "bad")
		if strings.Contains(res.stderr, "local.env") {
			t.Errorf("asked for a file of values: %q", res.stderr)
		}
	})
	t.Run("help", func(t *testing.T) {
		if res := deployVersion(r, "--help"); res.code != 0 {
			t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
	})
}

// Criterion 9.
func TestDeployVersionTagRefusals(t *testing.T) {
	t.Run("no tag on origin", func(t *testing.T) {
		r := deployRepo(t)
		wantRefusal(t, deployVersion(r, r.name, version), 1, version, "origin")
	})
	t.Run("no tag on origin, though a local tag has the name", func(t *testing.T) {
		r := deployRepo(t)
		r.tag(version, r.commit())
		r.pushMain()
		wantRefusal(t, deployVersion(r, r.name, version), 1, version, "origin")
	})
	t.Run("local tag names another commit", func(t *testing.T) {
		r := deployRepo(t)
		first := r.commit()
		second := r.commit()
		r.pushMain()
		r.tag(version, second)
		r.pushTag(version)
		r.git(r.dir, "tag", "-d", version)
		r.tag(version, first)
		wantRefusal(t, deployVersion(r, r.name, version), 1, version, "local")
	})
	t.Run("origin cannot be asked, though a local tag has the name", func(t *testing.T) {
		for _, onOrigin := range []bool{true, false} {
			r := deployRepo(t)
			first := r.commit()
			second := r.commit()
			r.pushMain()
			r.tag(version, map[bool]string{true: second, false: first}[onOrigin])
			r.git(r.dir, "config", "remote.origin.url", r.dir+"/does-not-exist")
			res := deployVersion(r, r.name, version)
			wantRefusal(t, res, 1, "fetching", version)
			if strings.Contains(res.stderr, "git tag -d") {
				t.Errorf("blamed the local tag when origin could not be asked: %q", res.stderr)
			}
		}
	})
	t.Run("commit not on origin/main", func(t *testing.T) {
		r := deployRepo(t)
		r.git(r.dir, "checkout", "--quiet", "-b", "side")
		side := r.commit()
		r.git(r.dir, "push", "--quiet", "origin", "side")
		r.tag(version, side)
		r.pushTag(version)
		r.git(r.dir, "checkout", "--quiet", "main")
		wantRefusal(t, deployVersion(r, r.name, version), 1, "origin/main")
	})
	t.Run("another process holds the lock", func(t *testing.T) {
		r, _ := released(t)
		f, err := os.OpenFile("/tmp/nommie-"+r.name+".lock", os.O_CREATE|os.O_RDWR, 0o666)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		wantRefusal(t, deployVersion(r, r.name, version), 1, r.name)
	})
}

// fakeGitHub answers the two requests of the gate and records them.
type fakeGitHub struct {
	runsStatus, jobsStatus int
	runs, jobs             string

	mu       sync.Mutex
	requests []string
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	g.mu.Lock()
	g.requests = append(g.requests, req.URL.RequestURI())
	g.mu.Unlock()
	switch req.URL.Path {
	case "/repos/owner/name/actions/workflows/ci.yml/runs":
		w.WriteHeader(g.runsStatus)
		_, _ = w.Write([]byte(g.runs))
	case "/repos/owner/name/actions/runs/77/jobs":
		w.WriteHeader(g.jobsStatus)
		_, _ = w.Write([]byte(g.jobs))
	default:
		http.NotFound(w, req)
	}
}

const oneRun = `{"workflow_runs":[{"id":77}]}`

func serve(t *testing.T, g *fakeGitHub) string {
	t.Helper()
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return srv.URL
}

func gateRun(r *repo, api string, args ...string) result {
	r.extra = []string{"GITHUB_API_URL=" + api}
	return deployVersion(r, append(args, r.name, version)...)
}

// Criterion 12: refusals that the gate itself makes.
func TestDeployVersionGateRefuses(t *testing.T) {
	cases := []struct {
		name string
		gh   *fakeGitHub
		want []string
	}{
		{
			name: "no CI run for the commit",
			gh:   &fakeGitHub{runsStatus: 200, runs: `{"workflow_runs":[]}`},
			want: []string{"no CI run"},
		},
		{
			name: "a job failed",
			gh: &fakeGitHub{runsStatus: 200, runs: oneRun, jobsStatus: 200, jobs: jobsAnswerOf(
				done("staging", "success"), done("release-test", "failure"))},
			want: []string{"release-test"},
		},
		{
			name: "CI still running",
			gh: &fakeGitHub{runsStatus: 200, runs: oneRun, jobsStatus: 200, jobs: jobsAnswerOf(
				done("staging", "success"), pending("release-test", "in_progress"))},
			want: []string{"running"},
		},
		{
			name: "documents alone",
			gh: &fakeGitHub{runsStatus: 200, runs: oneRun, jobsStatus: 200, jobs: jobsAnswerOf(
				done("staging", "success"), done("release-test", "skipped"))},
			want: []string{"documents"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, commit := released(t)
			gh := c.gh
			api := serve(t, gh)
			wantRefusal(t, gateRun(r, api), 1, c.want...)
			// A received answer is obeyed even with the flag.
			res := gateRun(r, api, "--ci-unreachable")
			wantRefusal(t, res, 1, c.want...)
			if strings.Contains(res.stderr, "going on") {
				t.Errorf("went on past a refusal: %q", res.stderr)
			}
			wantEmptyTmp(t, r)
			gh.mu.Lock()
			defer gh.mu.Unlock()
			if len(gh.requests) == 0 || !strings.Contains(gh.requests[0], "head_sha="+commit) ||
				!strings.Contains(gh.requests[0], "event=push") || !strings.Contains(gh.requests[0], "branch=main") {
				t.Errorf("the run was asked for as %v; want the push to main of %s", gh.requests, commit)
			}
		})
	}
}

func jobsAnswerOf(jobs ...job) string {
	body, err := json.Marshal(map[string]any{"jobs": jobs})
	if err != nil {
		panic(err)
	}
	return string(body)
}

// Criterion 12: GitHub cannot be asked.
func TestDeployVersionGateUnreachable(t *testing.T) {
	down := func(t *testing.T) string {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		return url
	}
	cases := []struct {
		name string
		api  func(t *testing.T) string
	}{
		{"cannot be reached", down},
		{"runs list answers 500", func(t *testing.T) string { return serve(t, &fakeGitHub{runsStatus: 500}) }},
		{"runs list answers 404", func(t *testing.T) string { return serve(t, &fakeGitHub{runsStatus: 404}) }},
		{"jobs list answers 403", func(t *testing.T) string {
			return serve(t, &fakeGitHub{runsStatus: 200, runs: oneRun, jobsStatus: 403})
		}},
		{"non-200 success code", func(t *testing.T) string {
			return serve(t, &fakeGitHub{runsStatus: 202, runs: oneRun})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _ := released(t)
			api := c.api(t)
			refused := gateRun(r, api)
			wantRefusal(t, refused, 1, "--ci-unreachable")
			// Without the flag the script stops at the gate: it neither says
			// it goes on nor reaches the clone.
			for _, went := range []string{"going on", "temporary clone", "images were tagged"} {
				if strings.Contains(refused.stderr, went) {
					t.Errorf("went on past the gate without the flag: stderr %q", refused.stderr)
				}
			}
			wantEmptyTmp(t, r)

			// With the flag the gate is passed over and the script goes on to
			// build, which the repository cannot do: it holds no
			// scripts/build-images. It must not refuse as the gate does.
			res := gateRun(r, api, "--ci-unreachable")
			if res.code == 0 || res.code == 2 {
				t.Errorf("exit %d, stderr %q; want it to go on and fail at the build", res.code, res.stderr)
			}
			if !strings.Contains(res.stderr, "release gate") || !strings.Contains(res.stderr, "--ci-unreachable") {
				t.Errorf("stderr %q does not say that it goes on without the gate", res.stderr)
			}
			wantEmptyTmp(t, r)
		})
	}
}

func TestDeployVersionOriginNotGitHub(t *testing.T) {
	r := deployRepo(t)
	commit := r.commit()
	r.pushMain()
	r.tag(version, commit)
	r.pushTag(version)
	// origin is still the local path.
	wantRefusal(t, deployVersion(r, r.name, version), 1, "GitHub")
	wantRefusal(t, deployVersion(r, "--ci-unreachable", r.name, version), 1, "GitHub")
	wantEmptyTmp(t, r)
}
