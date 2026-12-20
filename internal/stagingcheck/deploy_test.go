//go:build staging

package stagingcheck

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("not a number: %q", s)
	}
	return n
}

// Criteria 4, 6, 25 and 28: the deploy is made through the deployer's
// container, with the host's socket, as it is by hand on a host; it runs the
// migration and the publish step again, replaces no task of a service, and
// records that a person started it.
func TestDeployAgainWithNothingChanged(t *testing.T) {
	s := sharedSession(t)
	migrateBefore := mustAtoi(t, jobIteration(t, migrateService))
	publishBefore := mustAtoi(t, jobIteration(t, publishService))
	tasksBefore := tasksOfStack(t)
	tag := backendTag(t)

	// The deployer started under a version's name records that version, as
	// the poller starts it, though only the label changes.
	const version = "v2099.1.1"
	versionImage := "nommie-deployer:" + version
	mustDocker(t, "image", "tag", deployerImage(t), versionImage)
	t.Cleanup(func() {
		if out, err := docker(time.Minute, "image", "rm", versionImage); err != nil {
			t.Logf("removing the tag %s: %v\n%s", versionImage, err, out)
		}
		// What an ordinary deploy of local staging records, so that no later
		// status names a version that does not exist. A label of the service
		// replaces no task.
		if out, err := docker(time.Minute, "service", "update", "--detach", "--label-add",
			versionLabel+"=none", backendService); err != nil {
			t.Errorf("setting the label %s back to none: %v\n%s", versionLabel, err, out)
		}
	})

	out, err := runDeployerAs(versionImage, 5*time.Minute, nil, "deploy", "local")
	if err != nil {
		t.Fatalf("deploy through the deployer: %v\n%s", err, out)
	}
	requireSameTasks(t, tasksBefore, tasksOfStack(t), "a deploy of nothing changed")
	if got := backendTag(t); got != tag {
		t.Errorf("the backend runs %s after the deploy, want %s", got, tag)
	}
	if got := holdOf(t); got != "manual" {
		t.Errorf("the label %s is %q after a deploy that said nothing, want manual", holdLabel, got)
	}
	if got := versionOf(t); got != version {
		t.Errorf("the label %s is %q after a deploy by %s, want %s", versionLabel, got, versionImage, version)
	}
	requireNoConfig(t, lockConfig("local"), "after the deploy")

	if got := mustAtoi(t, jobIteration(t, migrateService)); got <= migrateBefore {
		t.Errorf("migrate run number = %d, want more than %d", got, migrateBefore)
	}
	if got := mustAtoi(t, jobIteration(t, publishService)); got <= publishBefore {
		t.Errorf("publish run number = %d, want more than %d", got, publishBefore)
	}

	migrateTasks := serviceTasks(t, migrateService)
	if len(migrateTasks) == 0 {
		t.Fatal("no migrate task")
	}
	if got := taskState(t, migrateTasks[0]); got != "complete" {
		t.Errorf("newest migrate task is %q, want complete", got)
	}
	const current = "the schema is already current"
	deadline := time.Now().Add(10 * time.Second)
	for {
		logs := serviceLogs(migrateTasks[0], true)
		if strings.Contains(logs, current) {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("migrate log lacks %q:\n%s", current, logs)
			break
		}
		time.Sleep(time.Second)
	}

	publishTasks := serviceTasks(t, publishService)
	if len(publishTasks) == 0 {
		t.Fatal("no publish task")
	}
	if got := taskState(t, publishTasks[0]); got != "complete" {
		t.Errorf("newest publish task is %q, want complete", got)
	}

	requireTwoBackends(t)

	status, _, reply, err := getMe(t.Context(), s.client)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || reply.User.DisplayName != s.name {
		t.Errorf("session made before the deploy: status %d, displayName %q, want 200 and %q", status, reply.User.DisplayName, s.name)
	}
}

// Criterion 22.
func TestDeployWithFailingMigrationLeavesBackends(t *testing.T) {
	restored := false
	t.Cleanup(func() {
		if restored {
			return
		}
		if out, _, err := deploy(t, 5*time.Minute); err != nil {
			t.Errorf("restoring deploy: %v\n%s", err, out)
		}
	})

	before := serviceTasks(t, backendService)
	slices.Sort(before)

	out, elapsed, err := deploy(t, 90*time.Second,
		"MIGRATE_DATABASE_URL=postgres://nommie_app@postgres:5432/nosuchdb")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("deploy error = %v, want a non-zero exit\n%s", err, out)
	}
	if elapsed >= 60*time.Second {
		t.Errorf("deploy took %s, want under sixty seconds", elapsed)
	}

	migrateTasks := serviceTasks(t, migrateService)
	if len(migrateTasks) == 0 {
		t.Fatal("no migrate task")
	}
	if got := taskState(t, migrateTasks[0]); got == "complete" {
		t.Fatalf("newest migrate task is complete, want a failure")
	}
	taskLog := strings.TrimSpace(serviceLogs(migrateTasks[0], true))
	if taskLog == "" {
		t.Error("the failed migrate task has no log to compare the deploy's output with")
	}
	for _, line := range strings.Split(taskLog, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.Contains(out, line) {
			t.Errorf("deploy output lacks the failed task's log line %q:\n%s", line, out)
		}
	}

	after := serviceTasks(t, backendService)
	slices.Sort(after)
	if !slices.Equal(before, after) {
		t.Errorf("backend task ids changed:\nbefore %v\nafter  %v", before, after)
	}
	// Criterion 20: the lock is gone when a step failed.
	requireNoConfig(t, lockConfig("local"), "after a deploy whose migration failed")

	out, _, err = deploy(t, 5*time.Minute)
	if err != nil {
		t.Fatalf("next ordinary deploy: %v\n%s", err, out)
	}
	restored = true
	requireTwoBackends(t)
}

// deployCopy is a copy of deploy/ whose Caddyfile change has rewritten.
func deployCopy(t *testing.T, change func(caddyfile string) string) string {
	t.Helper()
	folder := t.TempDir()
	copyDir(t, filepath.Join(repoRoot(t), "deploy"), folder)
	caddyfile := filepath.Join(folder, "Caddyfile")
	body, err := os.ReadFile(caddyfile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caddyfile, []byte(change(string(body))), 0o644); err != nil {
		t.Fatal(err)
	}
	return folder
}

// restoreAfter deploys from deploy/ when the test ends, unless it ends
// having passed and *unchanged says that it left the environment as an
// ordinary deploy does.
func restoreAfter(t *testing.T, unchanged *bool) {
	t.Helper()
	t.Cleanup(func() {
		if *unchanged && !t.Failed() {
			return
		}
		if out, _, err := deploy(t, 5*time.Minute); err != nil {
			t.Errorf("restoring deploy: %v\n%s", err, out)
		}
	})
}

// caddyCurrent is the set of files Caddy's volume names in current.
func caddyCurrent(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "exec", runningContainer(t, caddyService), "cat", "/etc/caddy/current"))
}

func sortedTasks(t *testing.T, service string) []string {
	t.Helper()
	tasks := serviceTasks(t, service)
	slices.Sort(tasks)
	return tasks
}

// pageWatch asks for the page four times a second until stopped, and keeps
// every answer that is not 200 within a second, so that a stall counts as a
// failure.
type pageWatch struct {
	stop     chan struct{}
	done     chan struct{}
	asked    int
	failures []string
}

func watchPage(t *testing.T) *pageWatch {
	t.Helper()
	w := &pageWatch{stop: make(chan struct{}), done: make(chan struct{})}
	ask := func() {
		w.asked++
		if status, err := pageStatusWithin(t, time.Second); err != nil || status != http.StatusOK {
			w.failures = append(w.failures, fmt.Sprintf("%s: status %d, error %v", time.Now().Format(time.TimeOnly), status, err))
		}
	}
	// The first answer is in before the caller goes on.
	ask()
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-w.stop:
				ask()
				return
			case <-ticker.C:
				ask()
			}
		}
	}()
	t.Cleanup(w.end)
	return w
}

// end stops the watch, once its last question is answered.
func (w *pageWatch) end() {
	select {
	case <-w.stop:
	default:
		close(w.stop)
	}
	<-w.done
}

// A deploy whose Caddyfile Caddy refuses fails within seconds, naming Caddy
// with Caddy's own error, and changes nothing: Caddy goes on serving the set
// from before, with no task replaced and no connection dropped, the publish
// step does not run, and current is unchanged, so a Caddy that starts again
// serves too.
func TestDeployWithBrokenCaddyfileFails(t *testing.T) {
	unchanged := false
	restoreAfter(t, &unchanged)
	folder := deployCopy(t, func(caddyfile string) string { return caddyfile + "\nnot a directive {\n" })

	caddyBefore := sortedTasks(t, caddyService)
	backendsBefore := sortedTasks(t, backendService)
	publishBefore := jobIteration(t, publishService)
	currentBefore := caddyCurrent(t)

	watch := watchPage(t)
	out, elapsed, err := deployFrom(t, folder, 90*time.Second)
	watch.end()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("deploy error = %v, want a non-zero exit\n%s", err, out)
	}
	if elapsed >= 30*time.Second {
		t.Errorf("deploy took %s, want under thirty seconds", elapsed)
	}
	for _, want := range []string{caddyService, "adapting config using caddyfile"} {
		if !strings.Contains(out, want) {
			t.Errorf("deploy output lacks %q:\n%s", want, out)
		}
	}
	if len(watch.failures) > 0 {
		t.Errorf("the page failed %d of %d times during the deploy:\n%s",
			len(watch.failures), watch.asked, strings.Join(watch.failures, "\n"))
	}

	if got := sortedTasks(t, caddyService); !slices.Equal(got, caddyBefore) {
		t.Errorf("caddy's task ids changed:\nbefore %v\nafter  %v", caddyBefore, got)
	}
	if got := sortedTasks(t, backendService); !slices.Equal(got, backendsBefore) {
		t.Errorf("backend task ids changed:\nbefore %v\nafter  %v", backendsBefore, got)
	}
	if got := jobIteration(t, publishService); got != publishBefore {
		t.Errorf("publish run number = %s, want %s: the publish job ran again", got, publishBefore)
	}
	requireNoConfig(t, lockConfig("local"), "after a deploy whose Caddyfile was refused")
	if status, err := pageStatus(t); err != nil || status != http.StatusOK {
		t.Errorf("after the deploy the page answers %d (%v), want 200", status, err)
	}
	if got := caddyCurrent(t); got != currentBefore {
		t.Errorf("current names %s after the deploy, want %s, as before it", got, currentBefore)
	}

	// A Caddy that starts again reads current, which names a set that loads.
	killed := runningContainer(t, caddyService)
	mustDocker(t, "kill", killed)
	deadline := time.Now().Add(30 * time.Second)
	for {
		ids := strings.Fields(mustDocker(t, "ps", "-q", "--no-trunc", "--filter", "status=running",
			"--filter", "label=com.docker.swarm.service.name="+caddyService))
		status, err := pageStatus(t)
		if len(ids) == 1 && ids[0] != killed && err == nil && status == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("30s after caddy was killed its running containers are %v and the page answers %d (%v), want a new one and 200", ids, status, err)
		}
		time.Sleep(time.Second)
	}
	unchanged = true
}

// A deploy of a Caddyfile that Caddy accepts reloads Caddy without
// replacing its task, and the site answers as the new Caddyfile says.
func TestDeployWithNewCaddyfileReloadsCaddy(t *testing.T) {
	// The new Caddyfile stays until a deploy from deploy/ replaces it.
	unchanged := false
	restoreAfter(t, &unchanged)
	value := rand.Text()
	const site = "{$SITE_ADDRESS} {\n"
	folder := deployCopy(t, func(caddyfile string) string {
		if !strings.Contains(caddyfile, site) {
			t.Fatalf("the Caddyfile has no line %q to add a header under", strings.TrimSpace(site))
		}
		return strings.Replace(caddyfile, site, site+"\theader X-Reload-Check "+value+"\n", 1)
	})
	caddyBefore := sortedTasks(t, caddyService)

	if out, _, err := deployFrom(t, folder, 5*time.Minute); err != nil {
		t.Fatalf("deploy of the changed Caddyfile: %v\n%s", err, out)
	}
	if got := sortedTasks(t, caddyService); !slices.Equal(got, caddyBefore) {
		t.Errorf("caddy's task ids changed:\nbefore %v\nafter  %v", caddyBefore, got)
	}
	resp, _ := getBody(t, "/", nil)
	if got := resp.Header.Get("X-Reload-Check"); got != value {
		t.Errorf("the page's X-Reload-Check is %q, want %q", got, value)
	}
}

// pageStatus asks the site, through Caddy, for its page.
func pageStatus(t *testing.T) (int, error) {
	t.Helper()
	return pageStatusWithin(t, 30*time.Second)
}

// pageStatusWithin is pageStatus with a limit on the whole request.
func pageStatusWithin(t *testing.T, limit time.Duration) (int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteURL+"/", nil)
	if err != nil {
		return 0, err
	}
	resp, err := newClient(nil).Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}
