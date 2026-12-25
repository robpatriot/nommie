//go:build staging && release

package stagingcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// relGitAt runs git with the committer time set, in whole seconds since 1970
// in the zone-less form git reads. The order of a deploy comes from commit
// times, so commits made in one second would have equal times.
func relGitAt(t *testing.T, dir, seconds string, args ...string) string {
	t.Helper()
	out, err := relRun(dir, append(relEnv(), "GIT_COMMITTER_DATE="+seconds+" +0000"), 60*time.Second, "git", args...)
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
	tasks, err := listTasks(service)
	if err != nil {
		t.Fatal(err)
	}
	return tasks
}

// listTasks is relTasks for a caller that must go on after a failure.
func listTasks(service string) ([]relTask, error) {
	out, err := docker(30*time.Second, "service", "ps", "-q", "--no-trunc", service)
	if err != nil {
		return nil, fmt.Errorf("listing tasks of %s: %w\n%s", service, err, out)
	}
	ids := strings.Fields(out)
	if len(ids) == 0 {
		return nil, nil
	}
	out, err = docker(30*time.Second, append([]string{"inspect", "--type", "task"}, ids...)...)
	if err != nil {
		return nil, fmt.Errorf("inspecting tasks of %s: %w\n%s", service, err, out)
	}
	var tasks []relTask
	if err := json.Unmarshal([]byte(out), &tasks); err != nil {
		return nil, fmt.Errorf("decoding tasks of %s: %w\n%s", service, err, out)
	}
	return tasks, nil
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

// The one release test that touches staging. scripts/test runs it alone,
// under --release, and leaves it out of --publishing, which runs the other
// release tests with no staging; it names this test in both, so a rename is
// made there too. A new test that deploys goes inside this one.
func TestReleaseDeployVersions(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	startTag := backendTag(t)
	start := time.Now()

	// At the end, pass or fail: the tag the backend ran at the start again,
	// with two backends.
	t.Cleanup(func() {
		env := append(os.Environ(), "IMAGE_TAG="+startTag, "BACKEND_REPLICAS=2")
		out, err := relRun(root, env, 110*time.Second, filepath.Join(root, "deploy", "scripts", "deploy"), "local")
		if err != nil {
			t.Errorf("restoring %s: %v\n%s", startTag, err, out)
		}
		t.Logf("release test took %s", time.Since(start).Round(time.Second))
	})

	// A repository of its own made from the working tree, with two commits
	// at fixed times: the order of a deploy comes from commit times, which
	// the build records, so commits made in one second would be no rollback.
	work := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	relGit(t, work, "init", "-b", "main")
	relCopyWorkingTree(t, root, work)
	relGit(t, work, "add", "-A")
	relGitAt(t, work, "1893456000", "commit", "-q", "-m", "first")
	c1 := strings.TrimSpace(relGit(t, work, "rev-parse", "HEAD"))
	relGitAt(t, work, "1893456060", "commit", "-q", "--allow-empty", "-m", "second")
	c2 := strings.TrimSpace(relGit(t, work, "rev-parse", "HEAD"))
	const v1, v2, v3 = "v2030.1.1", "v2030.1.2", "v2030.1.3"

	// The repository has no origin and holds no version's tag, so its builds
	// are told to go by the tags held, and record that their schema serves
	// every version: each deploy logs a warning of that.
	//
	// buildVersion builds a commit and names its deployer's image as the
	// version, as a registry's tag of the version would, on the host.
	buildVersion := func(commit, version string, limit time.Duration) (build, image string) {
		t.Helper()
		relGit(t, work, "checkout", "-q", "--detach", commit)
		build, err := relRun(work, relEnv(), limit, filepath.Join(work, "scripts", "build-images"), "--tags-as-held")
		if err != nil {
			t.Fatalf("building %s: %v\n%s", commit, err, build)
		}
		lines := strings.Split(strings.TrimSpace(build), "\n")
		if tag := lines[len(lines)-1]; tag != commit {
			t.Fatalf("build-images printed the tag %q, want %s\n%s", tag, commit, build)
		}
		image = "nommie-deployer:" + version
		mustDocker(t, "image", "tag", "nommie-deployer:"+commit, image)
		t.Cleanup(func() {
			if out, err := docker(30*time.Second, "image", "rm", image); err != nil {
				t.Errorf("removing the tag %s: %v\n%s", image, err, out)
			}
		})
		return build, image
	}
	// deployVersion deploys a commit as a host does: through the commit's own
	// deployer, started under the version's name. It returns what the build
	// and the deploy printed, each with a limit of its own.
	deployVersion := func(commit, version string, limit time.Duration) (build, deploy string) {
		t.Helper()
		build, image := buildVersion(commit, version, limit)
		deploy, err := runDeployerAs(image, limit, nil, "up", "local")
		if err != nil {
			t.Fatalf("deploying %s: %v\n%s", version, err, deploy)
		}
		if got := versionOf(t); got != version {
			t.Errorf("the backend service is labelled version %q, want %s", got, version)
		}
		return build, deploy
	}

	// 1st: the first commit.
	deployVersion(c1, v1, 150*time.Second)
	relCheckBackend(t, c1)
	id1 := relImageID(t, "nommie-backend:"+c1)
	// Every version shares Caddy's Dockerfile, so the deploys that follow
	// must leave Caddy's tasks, and its connections, alone.
	caddyTasks := serviceTasks(t, caddyService)
	slices.Sort(caddyTasks)
	checkCaddyAlone := func(version string) {
		t.Helper()
		after := serviceTasks(t, caddyService)
		slices.Sort(after)
		if !slices.Equal(caddyTasks, after) {
			t.Errorf("the deploy of %s changed Caddy's tasks:\nbefore %v\nafter  %v", version, caddyTasks, after)
		}
	}

	// 2nd: the second commit, in the ordinary order.
	began := time.Now()
	players := startPlay(t)
	_, out2 := deployVersion(c2, v2, 100*time.Second)
	players.finish(t, c1, c2)
	relCheckBackend(t, c2)
	checkCaddyAlone(v2)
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
	build3, out3 := deployVersion(c1, v3, 100*time.Second)
	relCheckBackend(t, c1)
	checkCaddyAlone(v3)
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

	// Nothing was built for the third.
	if got := relImageID(t, "nommie-backend:"+c1); got != id1 {
		t.Errorf("nommie-backend:%s is image %s after the rollback, was %s", c1, got, id1)
	}
	if n := strings.Count(build3, "is already built"); n != 5 {
		t.Errorf("the rollback's build reports %d images already built, want 5:\n%s", n, build3)
	}
	if strings.Contains(build3, "build-images: building") {
		t.Errorf("the rollback built an image:\n%s", build3)
	}

	// The deploys named their deployer's image nommie-deployer:local on the
	// host. The operator's commands run under that name alone, with no
	// version to hand.
	const local = "nommie-deployer:local"
	statusOf := func(key string) string {
		t.Helper()
		out, err := runDeployerAs(local, 60*time.Second, nil, "status", "local")
		if err != nil {
			t.Fatalf("status through %s: %v\n%s", local, err, out)
		}
		for _, line := range strings.Split(out, "\n") {
			if value, ok := strings.CutPrefix(line, key+": "); ok {
				return strings.TrimSpace(value)
			}
		}
		t.Fatalf("status through %s has no %q line:\n%s", local, key, out)
		return ""
	}

	// The status through the name reports the last version and its commit.
	if got := statusOf("version"); got != v3 {
		t.Errorf("status through %s: version %q, want %s", local, got, v3)
	}
	if got := statusOf("running"); got != c1 {
		t.Errorf("status through %s: running %q, want %s", local, got, c1)
	}

	// down leaves no service of the three stacks and keeps the data; up
	// through the same name brings back the same version and commit.
	if out, err := runDeployerAs(local, 120*time.Second, nil, "down", "local"); err != nil {
		t.Fatalf("down through %s: %v\n%s", local, err, out)
	}
	services := mustDocker(t, "service", "ls", "--format", "{{.Name}}")
	for _, name := range strings.Fields(services) {
		for _, stack := range []string{"nommie-local_", "nommie-local-migrate_", "nommie-local-publish_"} {
			if strings.HasPrefix(name, stack) {
				t.Errorf("service %s is left after down", name)
			}
		}
	}
	if out, err := docker(30*time.Second, "volume", "inspect", "nommie-local_postgres-data"); err != nil {
		t.Errorf("the volume nommie-local_postgres-data is gone after down: %v\n%s", err, out)
	}
	if out, err := runDeployerAs(local, 150*time.Second, nil, "up", "local"); err != nil {
		t.Fatalf("up through %s after down: %v\n%s", local, err, out)
	}
	// Postgres says as it starts how it last stopped. One that Swarm's stop
	// signal does not reach is killed, and says that it was interrupted.
	if log := mustDocker(t, "logs", runningContainer(t, postgresService)); !strings.Contains(log, "database system was shut down at") {
		t.Errorf("Postgres did not shut down cleanly at down; its log after up:\n%s", log)
	}
	relCheckBackend(t, c1)
	if got := statusOf("version"); got != v3 {
		t.Errorf("after down and up: version %q, want %s", got, v3)
	}
	if got := statusOf("running"); got != c1 {
		t.Errorf("after down and up: running %q, want %s", got, c1)
	}

	// up with a version, through the same name, deploys that version.
	const v4 = "v2030.1.4"
	_, next := buildVersion(c2, v4, 100*time.Second)
	if out, err := runDeployerAs(local, 150*time.Second, nil, "up", "local", v4); err != nil {
		t.Fatalf("up %s through %s: %v\n%s", v4, local, err, out)
	}
	relCheckBackend(t, c2)
	if got := versionOf(t); got != v4 {
		t.Errorf("the backend service is labelled version %q, want %s", got, v4)
	}
	if got, want := relImageID(t, local), relImageID(t, next); got != want {
		t.Errorf("%s is image %s after up %s, want %s of %s", local, got, v4, want, next)
	}

	// No deploy left its lock.
	requireNoConfig(t, lockConfig("local"), "after the deploys")
}
