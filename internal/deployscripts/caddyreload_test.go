package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests run a whole deploy against the stand-in for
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

// A refused reload fails the deploy with Caddy's own words, runs no later step,
// leaves current as it was and removes the set it copied.
func TestDeployFailsWhenCaddyRefusesTheReload(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "check")
	st.eng.addCaddySet("earlier", true)
	st.eng.set("DOCKER_CADDY_REFUSE", caddyRefusal)
	res := st.deployRun("check")
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	for _, want := range []string{"nommie-check_caddy", caddyRefusal, "deployer's resume check"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
		}
	}
	if stacks := st.stacksDeployed(); indexOf(stacks, "nommie-check-publish") >= 0 {
		t.Errorf("stacks deployed %v; want no publish step", stacks)
	}
	st.wantNoLock(t, "check")
	wantCurrent(t, st, "earlier")
	wantVolume(t, st, "current", "earlier")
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
		want := st.caddyFile(file, differences)
		got, err := os.ReadFile(filepath.Join(st.eng.caddyVolume(), set, file))
		if err != nil {
			t.Errorf("the set %s lacks %s: %v", set, file, err)
			continue
		}
		if string(got) != want {
			t.Errorf("the set's %s holds %q; want %q, for %s", file, got, want, differences)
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
