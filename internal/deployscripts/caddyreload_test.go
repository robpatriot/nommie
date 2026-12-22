package deployscripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// These tests run the real deploy/scripts/deploy against the stand-in for
// docker and read what the deploy left in the folder that stands for Caddy's
// volume.

const caddyRefusal = "adapting config using caddyfile: syntax error: the test's own"

// reloadCalls lists the deploy's `docker exec` calls that reload Caddy.
func (st *stage) reloadCalls() []string {
	var out []string
	for _, call := range st.eng.calls("exec ") {
		if strings.Contains(call, " caddy reload ") {
			out = append(out, call)
		}
	}
	return out
}

// step names a logged docker call by the step of the deploy it belongs to,
// or "" for any other call.
func step(call, stack string) string {
	switch {
	case strings.HasPrefix(call, "stack deploy ") && strings.HasSuffix(call, " "+stack):
		return "main stack"
	case strings.HasPrefix(call, "stack deploy ") && strings.HasSuffix(call, " "+stack+"-publish"):
		return "publish"
	case strings.HasPrefix(call, "service inspect ") && strings.Contains(call, "UpdateStatus"):
		return "wait"
	case strings.HasPrefix(call, "exec ") && strings.Contains(call, " caddy reload "):
		return "reload"
	}
	return ""
}

// steps lists the steps of the deploy in the order the log shows them, each
// run of the same step counted once.
func (st *stage) steps(environment string) []string {
	body, err := os.ReadFile(st.eng.log)
	if err != nil {
		st.tb.Fatal(err)
	}
	var out []string
	for call := range strings.SplitSeq(string(body), "\n") {
		s := step(call, "nommie-"+environment)
		if s != "" && (len(out) == 0 || out[len(out)-1] != s) {
			out = append(out, s)
		}
	}
	return out
}

// wantVolume fails unless Caddy's volume holds exactly the entries named.
func wantVolume(t *testing.T, st *stage, want ...string) {
	t.Helper()
	got := st.eng.caddyEntries()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("Caddy's volume holds %v; want %v", got, want)
	}
}

// wantCurrent fails unless current names the set, or, for "", is missing.
func wantCurrent(t *testing.T, st *stage, want string) {
	t.Helper()
	got, ok := st.eng.caddyCurrent()
	switch {
	case want == "" && ok:
		t.Errorf("current names %q; want no current", got)
	case want != "" && got != want:
		t.Errorf("current names %q (present: %v); want %q", got, ok, want)
	}
}

// differencesOf is the file of differences an environment uses.
func differencesOf(environment string) string {
	if environment == "local" {
		return "local"
	}
	return "public"
}

// Criterion 8: an ordinary deploy reloads Caddy once the main stack has
// converged and before the publish job; a rollback-order deploy publishes,
// updates the main stack and then reloads Caddy.
func TestDeployReloadsCaddyAfterTheMainStack(t *testing.T) {
	t.Parallel()
	t.Run("ordinary", func(t *testing.T) {
		t.Parallel()
		st := deployStage(t, "local")
		if res := st.deployRun("local"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		want := []string{"main stack", "wait", "reload", "publish"}
		if got := st.steps("local"); !slices.Equal(got, want) {
			t.Errorf("steps %v; want %v", got, want)
		}
	})
	t.Run("rollback", func(t *testing.T) {
		t.Parallel()
		st := deployStage(t, "local")
		images := st.imagesOf("local", deployTag)
		target := images[0]
		running := strings.Replace(target, deployTag, "newertag", 1)
		st.eng.set("DOCKER_HAVE", strings.Join(append(images, running), " "))
		st.eng.set("DOCKER_RUNNING_IMAGE", running)
		st.eng.set("DOCKER_TIMES", running+"=1700000100 "+target+"=1700000000")
		if res := st.deployRun("local"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		want := []string{"publish", "main stack", "wait", "reload"}
		if got := st.steps("local"); !slices.Equal(got, want) {
			t.Errorf("steps %v; want %v", got, want)
		}
	})
}

// Criteria 9, 10 and 11: a refused reload fails the deploy naming Caddy with
// the reload's own output, runs no later step, releases the lock, leaves
// current as it was and removes the set it copied. A deploy by a person
// says that the environment is held; an automatic one does not.
func TestDeployFailsWhenCaddyRefusesTheReload(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, startedBy := range []string{"", "manual", "automatic"} {
			for _, order := range []string{"ordinary", "rollback"} {
				t.Run(environment+" "+startedBy+" "+order, func(t *testing.T) {
					t.Parallel()
					st := deployStage(t, environment)
					if order == "rollback" {
						images := st.imagesOf(environment, deployTag)
						target := images[0]
						running := strings.Replace(target, deployTag, "newertag", 1)
						st.eng.set("DOCKER_HAVE", strings.Join(append(images, running), " "))
						st.eng.set("DOCKER_RUNNING_IMAGE", running)
						st.eng.set("DOCKER_TIMES", running+"=1700000100 "+target+"=1700000000")
					}
					st.eng.addCaddySet("earlier", true)
					st.eng.set("DOCKER_CADDY_REFUSE", caddyRefusal)
					var extra []string
					if startedBy != "" {
						extra = append(extra, "DEPLOY_STARTED_BY="+startedBy)
					}
					res := st.deployRun(environment, extra...)

					if res.code != 1 {
						t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
					}
					for _, want := range []string{"nommie-" + environment + "_caddy", caddyRefusal} {
						if !strings.Contains(res.stderr, want) {
							t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
						}
					}
					if got := st.steps(environment); len(got) == 0 || got[len(got)-1] != "reload" {
						t.Errorf("steps %v; want none after the reload", got)
					}
					if runs := st.eng.calls("run "); len(runs) != 0 {
						t.Errorf("docker run calls %v; want no check of the site", runs)
					}
					st.wantNoLock(t, environment)

					held := strings.Contains(res.stderr, "held") && strings.Contains(res.stderr, "deploy/scripts/resume "+environment)
					if wantHeld := startedBy != "automatic"; held != wantHeld {
						t.Errorf("stderr %q: says the environment is held: %v, want %v", res.stderr, held, wantHeld)
					}

					wantCurrent(t, st, "earlier")
					wantVolume(t, st, "current", "earlier")
				})
			}
		}
	}
}

// Criterion 11: a refused reload of the set current already names leaves it
// in place.
func TestDeployKeepsTheCurrentSetWhenItsReloadIsRefused(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	set := st.caddySet("local")
	st.eng.addCaddySet(set, true)
	st.eng.set("DOCKER_CADDY_REFUSE", caddyRefusal)
	if res := st.deployRun("local"); res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	wantCurrent(t, st, set)
	wantVolume(t, st, "current", set)
}

// Criteria 12 and 14: an accepted reload points current at the new set and
// removes every other set, whether or not an earlier deploy left a current.
func TestDeployPointsCurrentAtTheReloadedSet(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment+" after an earlier deploy", func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			st.eng.addCaddySet("earlier", true)
			st.eng.addCaddySet("refused", false)
			if err := os.MkdirAll(filepath.Join(st.eng.caddyVolume(), ".interrupted.tmp"), 0o755); err != nil {
				t.Fatal(err)
			}
			if res := st.deployRun(environment); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			set := st.caddySet(differencesOf(environment))
			wantCurrent(t, st, set)
			wantVolume(t, st, "current", set)
			wantSetOfStage(t, st, set, differencesOf(environment))
		})
		t.Run(environment+" first deploy", func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			if res := st.deployRun(environment); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			set := st.caddySet(differencesOf(environment))
			wantCurrent(t, st, set)
			wantVolume(t, st, "current", set)
			wantSetOfStage(t, st, set, differencesOf(environment))
			if got := st.reloadCalls(); len(got) != 1 || !strings.Contains(got[0], "/etc/caddy/"+set+"/Caddyfile") {
				t.Errorf("reload calls %v; want one, of /etc/caddy/%s/Caddyfile", got, set)
			}
		})
	}
}

// wantSetOfStage fails unless the volume's set holds the stage's files for
// the differences, under the names Caddy reads.
func wantSetOfStage(t *testing.T, st *stage, set, differences string) {
	t.Helper()
	for _, file := range caddyFiles {
		source := file
		if file != "Caddyfile" {
			source += "." + differences
		}
		want, err := os.ReadFile(filepath.Join(st.deploy, source))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(st.eng.caddyVolume(), set, file))
		if err != nil {
			t.Errorf("the set %s lacks %s: %v", set, file, err)
			continue
		}
		if string(got) != string(want) {
			t.Errorf("the set's %s holds %q; want %q, of %s", file, got, want, source)
		}
	}
}

// Criterion 13: a deploy of the set current already names copies nothing,
// still has Caddy reload it, and changes nothing in the volume.
func TestDeployOfTheCurrentSetCopiesNothing(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	set := st.caddySet("local")
	st.eng.addCaddySet(set, true)
	st.eng.addCaddySet("left-over", false)
	if res := st.deployRun("local"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	// The read of current and the reload, and nothing that writes.
	if got := st.eng.caddyExecCalls(); len(got) != 2 || !strings.Contains(got[1], " caddy reload ") {
		t.Errorf("exec calls %v; want the read of current and one reload", got)
	}
	// The set added stands for the deploy's own, with other contents: a copy
	// would have changed them.
	body, err := os.ReadFile(filepath.Join(st.eng.caddyVolume(), set, "Caddyfile"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "# earlier\n" {
		t.Errorf("the set's Caddyfile holds %q; want it as it was, copied nothing", body)
	}
	wantCurrent(t, st, set)
	wantVolume(t, st, "current", set, "left-over")
}

// Criterion 15: with no running Caddy container, or more than one, on the
// daemon's host, the deploy fails naming Caddy and runs no later step.
func TestDeployFailsWithoutExactlyOneCaddyContainer(t *testing.T) {
	t.Parallel()
	for _, count := range []string{"0", "2"} {
		t.Run(count, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "local")
			st.eng.set("DOCKER_CADDY_CONTAINERS", count)
			res := st.deployRun("local")
			if res.code != 1 {
				t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			if !strings.Contains(res.stderr, "nommie-local_caddy") {
				t.Errorf("stderr %q; want it to name nommie-local_caddy", res.stderr)
			}
			if stacks := st.stacksDeployed(); indexOf(stacks, "nommie-local-publish") >= 0 {
				t.Errorf("stacks deployed %v; want no publish step", stacks)
			}
			if got := st.eng.caddyExecCalls(); len(got) != 0 {
				t.Errorf("exec calls %v; want none", got)
			}
			if runs := st.eng.calls("run "); len(runs) != 0 {
				t.Errorf("docker run calls %v; want no check of the site", runs)
			}
			st.wantNoLock(t, "local")
		})
	}
}

// Criterion 16: the stack is rendered with none of the hashes of Caddy's
// files, and names no config: they reach Caddy through its volume.
func TestDeployRendersTheStackWithoutCaddysConfigs(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	if res := st.deployRun("local"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	env := st.eng.configEnv()
	for _, name := range []string{"CADDYFILE_HASH", "DYNAMIC_DNS_HASH", "GRAFANA_SITE_HASH"} {
		if value, ok := env[name]; ok {
			t.Errorf("the stack was rendered with %s=%s; want it unset", name, value)
		}
	}
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "stack.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if line := regexp.MustCompile(`(?m)^\s*configs:.*$`).FindString(string(body)); line != "" {
		t.Errorf("deploy/stack.yaml names configs (%q); want none", line)
	}
}

// A set already in the volume, left by a deploy that ended before current
// moved, is reloaded as it is, and current then names it.
func TestDeployReloadsASetAlreadyInTheVolume(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	set := st.caddySet("local")
	st.eng.addCaddySet("earlier", true)
	st.eng.addCaddySet(set, false)
	if res := st.deployRun("local"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	// The set added stands for the deploy's own, with other contents: a copy
	// would have changed them.
	body, err := os.ReadFile(filepath.Join(st.eng.caddyVolume(), set, "Caddyfile"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "# earlier\n" {
		t.Errorf("the set's Caddyfile holds %q; want it as it was, copied nothing", body)
	}
	wantCurrent(t, st, set)
	wantVolume(t, st, "current", set)
}
