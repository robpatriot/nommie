//go:build staging && release

package stagingcheck

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// relEnv isolates git from the user's configuration and gives it an identity.
func relEnv() []string {
	return append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Release Test", "GIT_AUTHOR_EMAIL=release@example.test",
		"GIT_COMMITTER_NAME=Release Test", "GIT_COMMITTER_EMAIL=release@example.test",
	)
}

// relRun runs a command with a limit and returns its combined output.
func relRun(dir string, env []string, limit time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func relGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := relRun(dir, relEnv(), 60*time.Second, "git", args...)
	if err != nil {
		t.Fatalf("git %s (in %s): %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return out
}

// relCopyWorkingTree copies the files git would commit from the real
// checkout, less those deleted from disk.
func relCopyWorkingTree(t *testing.T, src, dst string) {
	t.Helper()
	list := relGit(t, src, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	for _, rel := range strings.Split(list, "\x00") {
		if rel == "" {
			continue
		}
		from := filepath.Join(src, rel)
		to := filepath.Join(dst, rel)
		info, err := os.Lstat(from)
		if err != nil {
			continue // deleted from disk
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(from)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, to); err != nil {
				t.Fatal(err)
			}
		case info.Mode().IsRegular():
			data, err := os.ReadFile(from)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(to, data, info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
		}
	}
}

type relTask struct {
	ID           string
	CreatedAt    time.Time
	DesiredState string
	Spec         struct {
		ContainerSpec struct{ Image string }
	}
	Status struct {
		Timestamp time.Time
		State     string
	}
}

func relTasks(t *testing.T, service string) []relTask {
	t.Helper()
	ids := serviceTasks(t, service)
	if len(ids) == 0 {
		return nil
	}
	out := mustDocker(t, append([]string{"inspect", "--type", "task"}, ids...)...)
	var tasks []relTask
	if err := json.Unmarshal([]byte(out), &tasks); err != nil {
		t.Fatalf("decoding tasks of %s: %v\n%s", service, err, out)
	}
	return tasks
}

func relImageID(t *testing.T, image string) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "image", "inspect", "--format", "{{.Id}}", image))
}

// relCheckBackend checks that the backend service runs the commit's image and
// that every answer of /api/version is the commit.
func relCheckBackend(t *testing.T, commit string) {
	t.Helper()
	if got := backendTag(t); got != commit {
		t.Errorf("backend service runs tag %s, want %s", got, commit)
	}
	for range 8 {
		resp, body := getBody(t, "/api/version", nil)
		var got struct{ Commit string }
		if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &got) != nil || got.Commit != commit {
			t.Fatalf("GET /api/version = %d %q, want commit %s", resp.StatusCode, body, commit)
		}
	}
}

func TestReleaseDeployVersions(t *testing.T) {
	root := repoRoot(t)
	startTag := backendTag(t)
	start := time.Now()

	var commits []string
	// At the end, pass or fail: the tag the backend ran at the start again,
	// with two backends, then the images this test made removed.
	t.Cleanup(func() {
		env := append(os.Environ(), "IMAGE_TAG="+startTag, "BACKEND_REPLICAS=2")
		out, err := relRun(root, env, 110*time.Second, filepath.Join(root, "deploy", "deploy"), "local")
		if err != nil {
			t.Errorf("restoring %s: %v\n%s", startTag, err, out)
		}
		for _, c := range commits {
			for _, name := range []string{"backend", "frontend", "fakeidp"} {
				image := "nommie-" + name + ":" + c
				// Swarm keeps the exited containers of old tasks as history,
				// and they hold the image. Only those of local staging's own
				// stacks are removed, and nothing is forced.
				for _, stack := range []string{"nommie-local", "nommie-local-migrate", "nommie-local-publish"} {
					ids, err := docker(30*time.Second, "ps", "-a", "-q",
						"--filter", "ancestor="+image,
						"--filter", "status=exited",
						"--filter", "label=com.docker.stack.namespace="+stack)
					if err != nil {
						t.Errorf("listing exited containers of %s in %s: %v\n%s", image, stack, err, ids)
						continue
					}
					if f := strings.Fields(ids); len(f) > 0 {
						if out, err := docker(60*time.Second, append([]string{"rm"}, f...)...); err != nil {
							t.Errorf("removing exited containers of %s: %v\n%s", image, err, out)
						}
					}
				}
				if out, err := docker(30*time.Second, "rmi", image); err != nil {
					t.Errorf("removing %s: %v\n%s", image, err, out)
				}
			}
		}
		if listed, err := docker(30*time.Second, "image", "ls", "--format", "{{.Repository}}:{{.Tag}}"); err != nil {
			t.Errorf("listing images: %v\n%s", err, listed)
		} else {
			for _, c := range commits {
				if strings.Contains(listed, c) {
					t.Errorf("an image tagged %s is left behind:\n%s", c, listed)
				}
			}
		}
		t.Logf("release test took %s", time.Since(start).Round(time.Second))
	})

	base := t.TempDir()
	work := filepath.Join(base, "work")
	origin := filepath.Join(base, "origin.git")
	checkout := filepath.Join(base, "checkout")
	tmp := filepath.Join(base, "tmp")
	for _, d := range []string{work, tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	relGit(t, base, "init", "--bare", "-b", "main", origin)
	relGit(t, work, "init", "-b", "main")
	relCopyWorkingTree(t, root, work)
	relGit(t, work, "remote", "add", "origin", origin)
	relGit(t, work, "add", "-A")
	relGit(t, work, "commit", "-q", "-m", "first")
	c1 := strings.TrimSpace(relGit(t, work, "rev-parse", "HEAD"))
	relGit(t, work, "commit", "-q", "--allow-empty", "-m", "second")
	c2 := strings.TrimSpace(relGit(t, work, "rev-parse", "HEAD"))
	commits = []string{c1, c2}
	const v1, v2, v3 = "v2030.1.1", "v2030.1.2", "v2030.1.3"
	relGit(t, work, "tag", v1, c1)
	relGit(t, work, "tag", v2, c2)
	relGit(t, work, "tag", v3, c1)
	relGit(t, work, "push", "-q", "origin", "main", "refs/tags/"+v1, "refs/tags/"+v2, "refs/tags/"+v3)

	// The checkout: on another commit, with a tracked file changed and an
	// untracked file.
	relGit(t, base, "clone", "-q", origin, checkout)
	relGit(t, checkout, "checkout", "-q", "-b", "elsewhere")
	if err := os.WriteFile(filepath.Join(checkout, "elsewhere.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	relGit(t, checkout, "add", "elsewhere.txt")
	relGit(t, checkout, "commit", "-q", "-m", "third, not on main")
	tracked := filepath.Join(checkout, "docs", "testing.md")
	f, err := os.OpenFile(tracked, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\nuncommitted change\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "untracked.txt"), []byte("y\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	snapshot := func() [4]string {
		return [4]string{
			relGit(t, checkout, "rev-parse", "HEAD"),
			relGit(t, checkout, "symbolic-ref", "--short", "HEAD"),
			relGit(t, checkout, "status", "--porcelain"),
			relGit(t, checkout, "worktree", "list"),
		}
	}
	before := snapshot()

	env := append(relEnv(), "BACKEND_REPLICAS=2", "TMPDIR="+tmp)
	deployVersion := func(version string, limit time.Duration) string {
		t.Helper()
		out, err := relRun(checkout, env, limit, filepath.Join(checkout, "deploy", "deploy-version"), "local", version)
		if err != nil {
			t.Fatalf("deploy-version local %s: %v\n%s", version, err, out)
		}
		return out
	}

	// 1st: the first commit.
	deployVersion(v1, 150*time.Second)
	relCheckBackend(t, c1)
	id1 := relImageID(t, "nommie-backend:"+c1)

	// 2nd: the second commit, in the ordinary order.
	began := time.Now()
	out2 := deployVersion(v2, 100*time.Second)
	relCheckBackend(t, c2)
	if strings.Contains(out2, "rollback from") {
		t.Errorf("the second deploy says it is a rollback:\n%s", out2)
	}
	var newest time.Time
	for _, p := range relTasks(t, publishService) {
		if p.CreatedAt.After(began) && p.CreatedAt.After(newest) {
			newest = p.CreatedAt
		}
	}
	if newest.IsZero() {
		t.Fatal("no publish task was created by the second deploy")
	}
	running := 0
	for _, b := range relTasks(t, backendService) {
		if !strings.Contains(b.Spec.ContainerSpec.Image, c2) || b.DesiredState != "running" || b.Status.State != "running" {
			continue
		}
		running++
		if !newest.After(b.Status.Timestamp) {
			t.Errorf("publish task created at %s, before backend task %s was running at %s", newest, b.ID, b.Status.Timestamp)
		}
	}
	if running != 2 {
		t.Errorf("%d running backend tasks on %s, want 2", running, c2)
	}

	// 3rd: the first commit again under a new tag, a rollback.
	began = time.Now()
	out3 := deployVersion(v3, 100*time.Second)
	relCheckBackend(t, c1)
	if !strings.Contains(out3, "rollback from") {
		t.Errorf("the third deploy does not say it is a rollback:\n%s", out3)
	}
	var published time.Time
	for _, p := range relTasks(t, publishService) {
		if p.CreatedAt.After(began) && p.CreatedAt.After(published) {
			published = p.CreatedAt
			if p.Status.State != "complete" {
				t.Errorf("publish task of the rollback is %s, want complete", p.Status.State)
			}
		}
	}
	// Completion time of the newest publish task.
	var completed time.Time
	for _, p := range relTasks(t, publishService) {
		if p.CreatedAt.Equal(published) {
			completed = p.Status.Timestamp
		}
	}
	if published.IsZero() {
		t.Fatal("no publish task was created by the rollback")
	}
	var firstNew time.Time
	newBackends := 0
	for _, b := range relTasks(t, backendService) {
		if !b.CreatedAt.After(began) {
			continue
		}
		newBackends++
		if firstNew.IsZero() || b.CreatedAt.Before(firstNew) {
			firstNew = b.CreatedAt
		}
	}
	if newBackends == 0 {
		t.Fatal("no backend task was created by the rollback")
	}
	if completed.After(firstNew) {
		t.Errorf("publish completed at %s, after the first new backend task was created at %s", completed, firstNew)
	}

	// 15: nothing was built for the third.
	if got := relImageID(t, "nommie-backend:"+c1); got != id1 {
		t.Errorf("nommie-backend:%s is image %s after the rollback, was %s", c1, got, id1)
	}
	if n := strings.Count(out3, "is already built"); n != 4 {
		t.Errorf("the rollback reports %d images already built, want 4:\n%s", n, out3)
	}
	if strings.Contains(out3, "build-images: building") {
		t.Errorf("the rollback built an image:\n%s", out3)
	}

	// 16: the checkout and the temporary folder are as they were.
	if after := snapshot(); after != before {
		t.Errorf("checkout changed:\nbefore %q\nafter  %q", before, after)
	}
	left, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range left {
		t.Errorf("temporary folder left behind: %s", e.Name())
	}
}
