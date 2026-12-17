package deployscripts_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"syscall"
	"testing"
)

const version = "v2027.3.1"

// Every case here is one the script refuses before it reaches the clone's
// scripts. None of these tests runs in parallel: each repository has an
// environment of its own, so that its lock file, which is machine-wide, never
// meets another run's.

func deployRepo(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	r.name = fmt.Sprintf("check-%x", rand.Uint64())
	t.Cleanup(func() { _ = os.Remove("/tmp/nommie-" + r.name + ".lock") })
	installScript(t, r.dir, "deploy-version")
	installScript(t, r.dir, "check-version")
	if err := os.WriteFile(r.dir+"/deploy/"+r.name+".env", []byte("SOMETHING=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.commit()
	r.pushMain()
	return r
}

// released is a repository whose tip of main on origin is tagged version on
// origin.
func released(t *testing.T) (r *repo, commit string) {
	t.Helper()
	r = deployRepo(t)
	commit = r.commit()
	r.pushMain()
	r.tag(version, commit)
	r.pushTag(version)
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

func TestDeployVersionUsageErrors(t *testing.T) {
	r := deployRepo(t)
	t.Run("number of arguments", func(t *testing.T) {
		for _, args := range [][]string{
			nil,
			{r.name},
			{r.name, version, "extra"},
		} {
			wantRefusal(t, deployVersion(r, args...), 2)
		}
	})
	// Criterion 6: the flag of the old release gate is unknown.
	t.Run("--ci-unreachable is an unknown flag", func(t *testing.T) {
		for _, args := range [][]string{
			{"--ci-unreachable", r.name, version},
			{r.name, "--ci-unreachable", version},
			{r.name, version, "--ci-unreachable"},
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
