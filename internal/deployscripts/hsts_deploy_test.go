package deployscripts_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests are of the file hsts in the set of Caddy's files that
// deploy/scripts/deploy loads: Strict-Transport-Security on a public
// environment, and nothing on local staging.

const hstsLine = `header Strict-Transport-Security "max-age=31536000"`

// realHSTSStage is a deploy stage of the environment holding the repository's
// two hsts files.
func realHSTSStage(t *testing.T, environment string) *stage {
	t.Helper()
	st := deployStage(t, environment)
	for _, name := range []string{"hsts.public", "hsts.local"} {
		st.write("deploy/"+name, readFile(t, filepath.Join("..", "..", "deploy", name)), 0o644)
	}
	return st
}

// deployedSet deploys, and returns the name of the set Caddy was told to load.
func deployedSet(t *testing.T, st *stage, environment string) string {
	t.Helper()
	if res := st.deployRun(environment); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	set, ok := st.eng.caddyCurrent()
	if !ok || set == "" {
		t.Fatal("no set was loaded")
	}
	return set
}

// hstsOf is the hsts file of a set in Caddy's volume.
func hstsOf(t *testing.T, st *stage, set string) string {
	t.Helper()
	return readFile(t, filepath.Join(st.eng.caddyVolume(), set, "hsts"))
}

func TestPublicDeploySendsHSTSForAYear(t *testing.T) {
	t.Parallel()
	st := realHSTSStage(t, "check")
	body := hstsOf(t, st, deployedSet(t, st, "check"))
	if got, want := codeLines(body), []string{hstsLine}; !slices.Equal(got, want) {
		t.Errorf("a public set's hsts holds %q besides comments; want %q", got, want)
	}
}

func TestLocalDeploySendsNoHSTS(t *testing.T) {
	t.Parallel()
	st := realHSTSStage(t, "local")
	wantCommentAlone(t, hstsOf(t, st, deployedSet(t, st, "local")))
}

// A set is named for what it holds: a changed hsts file makes a new set, which
// Caddy is told to load.
func TestDeployOfAChangedHSTSFileMakesANewSet(t *testing.T) {
	t.Parallel()
	changes := map[string]func(string) string{
		"another max-age": func(body string) string {
			return strings.Replace(body, "max-age=31536000", "max-age=86400", 1)
		},
		"a line added": func(body string) string { return body + "# more\n" },
	}
	for _, environment := range environments {
		for name, change := range changes {
			t.Run(environment+", "+name, func(t *testing.T) {
				t.Parallel()
				st := realHSTSStage(t, environment)
				file := "hsts.local"
				if environment != "local" {
					file = "hsts.public"
				}
				before := readFile(t, filepath.Join(st.deploy, file))
				after := change(before)
				if after == before {
					// Local staging's file holds no max-age to change.
					after = before + hstsLine + "\n"
				}

				first := deployedSet(t, st, environment)
				if again := deployedSet(t, st, environment); again != first {
					t.Fatalf("with nothing changed the set was %q, then %q; want one set", first, again)
				}
				reloads := len(st.reloadCalls())

				st.write("deploy/"+file, after, 0o644)
				second := deployedSet(t, st, environment)
				if second == first {
					t.Fatalf("the set stayed %q with %s changed", first, file)
				}
				if got := hstsOf(t, st, second); got != after {
					t.Errorf("the new set's hsts holds %q; want %q", got, after)
				}
				calls := st.reloadCalls()
				if len(calls) != reloads+1 || !strings.Contains(calls[len(calls)-1], "/etc/caddy/"+second+"/Caddyfile") {
					t.Errorf("reload calls %v; want one more, of the set %s", calls, second)
				}
			})
		}
	}
}
