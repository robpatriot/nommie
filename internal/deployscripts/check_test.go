package deployscripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The deployer's check and the rules for stored
// values it shares with a deploy.

// needsSecrets are the secrets the public stacks name.
var needsSecrets = []string{"cloudflare_api_token", "database_owner_password", "database_password", "google_client_secret"}

const needsNoValues = "no values are stored"

func needsSecretLine(name string) string { return "the secret " + name + " is missing" }

// needsBare is a stage with the real public stack files, and nothing in the
// swarm.
func needsBare(t *testing.T) *stage {
	t.Helper()
	st := newStage(t)
	st.useRealStacks()
	for _, name := range []string{"migrate.yaml", "publish.yaml"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "deploy", name))
		if err != nil {
			t.Fatal(err)
		}
		st.write("deploy/"+name, string(body), 0o644)
	}
	return st
}

func (st *stage) addNeededSecrets(environment string, without ...string) {
	st.tb.Helper()
	for _, name := range needsSecrets {
		if !slices.Contains(without, name) {
			st.eng.addSecret("nommie-" + environment + "_" + name)
		}
	}
}

// needsReady is a stage whose environment check has everything.
func needsReady(t *testing.T) *stage {
	t.Helper()
	st := needsBare(t)
	st.addNeededSecrets("check")
	st.eng.addConfig(valuesConfig("check"), st.example())
	return st
}

func outLines(out string) []string {
	if out == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

// wantFaults checks an exit of 3 with exactly these lines, in any order.
func wantFaults(t *testing.T, res result, want ...string) {
	t.Helper()
	got := outLines(res.stdout)
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if res.code != 3 || !slices.Equal(got, want) {
		t.Errorf("exit %d, stdout %q, stderr %q; want 3 and the lines %q", res.code, res.stdout, res.stderr, want)
	}
}

// Criterion 2: every fault, one to a line, of values and of secrets.
func TestNeedsCheckPrintsEveryFault(t *testing.T) {
	t.Parallel()
	st := needsBare(t)
	st.addNeededSecrets("check", "google_client_secret", "database_password")
	stored := withLine(withLine(st.example(), "SITE_BACKENDS", ""), "SITE_CLIENT_ID", "SITE_CLIENT_ID=")
	st.eng.addConfig(valuesConfig("check"), stored)
	res := st.run("", "check", "check")
	lines := outLines(res.stdout)
	if res.code != 3 || len(lines) != 4 {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 3 and four lines", res.code, res.stdout, res.stderr)
	}
	for _, want := range []string{"SITE_BACKENDS is missing", needsSecretLine("google_client_secret"), needsSecretLine("database_password")} {
		if !slices.Contains(lines, want) {
			t.Errorf("lines %q lack %q", lines, want)
		}
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "SITE_CLIENT_ID ") }) {
		t.Errorf("lines %q name no SITE_CLIENT_ID", lines)
	}
}

// Criterion 2: only the stored values count.
func TestNeedsCheckReadsOnlyTheStoredValues(t *testing.T) {
	t.Parallel()
	st := needsReady(t)
	st.eng.addConfig(valuesConfig("check"), withLine(st.example(), "SITE_BACKENDS", ""))
	res := st.runWith([]string{"SITE_BACKENDS=2"}, "", "check", "check")
	wantFaults(t, res, "SITE_BACKENDS is missing")
}

// Criterion 2: a secret the environment's stacks name that the swarm lacks.
func TestNeedsCheckNamesAMissingSecret(t *testing.T) {
	t.Parallel()
	const name = "database_password"
	st := needsBare(t)
	st.addNeededSecrets("check", name)
	// Neither another environment's nor a longer name will do.
	st.eng.addSecret("nommie-other_" + name)
	st.eng.addSecret("nommie-check_" + name + "_old")
	st.eng.addConfig(valuesConfig("check"), st.example())
	wantFaults(t, st.run("", "check", "check"), needsSecretLine(name))
}

// Criterion 2: the secrets of every stack of a public environment, the
// migration's, the publish step's and the public differences among them; local
// staging's differences are not among them.
func TestNeedsCheckReadsEveryStackOfThePublicSite(t *testing.T) {
	t.Parallel()
	st := needsReady(t)
	block := func(name string) string {
		return "secrets:\n  " + name + ":\n    name: ${STACK:?}_" + name + "\n    external: true\n"
	}
	st.write("deploy/stack.public.yaml", block("of_public"), 0o644)
	st.write("deploy/migrate.yaml", block("of_migrate"), 0o644)
	st.write("deploy/publish.yaml", block("of_publish"), 0o644)
	st.write("deploy/stack.local.yaml", block("of_local"), 0o644)
	wantFaults(t, st.run("", "check", "check"),
		needsSecretLine("of_public"), needsSecretLine("of_migrate"), needsSecretLine("of_publish"))
}

// With nothing stored that is said, and the secrets are still checked.
func TestNeedsCheckWithNothingStored(t *testing.T) {
	t.Parallel()
	st := needsBare(t)
	st.addNeededSecrets("check")
	// Configs that only begin with the name are not the values.
	st.eng.addConfig(valuesConfig("check")+"_old", st.example())
	wantFaults(t, st.run("", "check", "check"), needsNoValues)
}

// Criterion 3.
func TestNeedsCheckWhenDockerCannotBeAsked(t *testing.T) {
	t.Parallel()
	for name, setting := range map[string][2]string{
		"the configs cannot be listed": {"DOCKER_FAIL", "config:ls"},
		"the values cannot be read":    {"DOCKER_FAIL", "config:inspect"},
		"the secrets cannot be listed": {"DOCKER_FAIL", "secret:ls"},
		"no swarm":                     {"DOCKER_NO_SWARM", "1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := needsReady(t)
			st.eng.set(setting[0], setting[1])
			res := st.run("", "check", "check")
			if res.code != 1 || res.stdout != "" || res.stderr == "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 1, nothing on stdout and a reason", res.code, res.stdout, res.stderr)
			}
		})
	}
}

var needsLooking = regexp.MustCompile(`^(config (ls|inspect)|secret (ls|inspect)|service (ls|inspect)) `)

// With nothing at fault it prints nothing and exits 0. No lock is taken or
// waited for, and nothing is changed.
func TestNeedsCheckTakesNoLockAndChangesNothing(t *testing.T) {
	t.Parallel()
	st := needsReady(t)
	id := st.hold("check", "another deploy")
	before := len(st.eng.calls(""))
	res := st.run("", "check", "check")
	if res.code != 0 || res.stdout != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want 0 and nothing, with the lock held by another", res.code, res.stdout, res.stderr)
	}
	st.wantLockHeld(t, "check", id)
	for _, call := range st.eng.calls("")[before:] {
		if call != "" && !needsLooking.MatchString(call+" ") {
			t.Errorf("docker call %q is not a look", call)
		}
	}
}
