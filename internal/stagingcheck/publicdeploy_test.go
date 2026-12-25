//go:build staging

package stagingcheck

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests of a public environment run the deploy script from a temporary
// copy of deploy/, for an environment named check, so that they touch neither
// a real environment's values nor a secret in use. The values they need are
// stored in the swarm as the config nommie-check_values and removed when the
// test ends.

const (
	checkEnvironment = "check"
	checkStack       = "nommie-check"
	checkValuesName  = "nommie-check_values"
)

var checkSecrets = []string{
	"database_owner_password",
	"database_password",
	"google_client_secret",
	"cloudflare_api_token",
}

// checkFolder copies deploy/ without any .env file and, when values is set,
// stores the example's values as the environment's.
func checkFolder(t *testing.T, values bool) string {
	t.Helper()
	requireNoConfig(t, checkValuesName, "before the test")
	requireNoConfig(t, lockConfig(checkEnvironment), "before the test")
	folder := t.TempDir()
	copyDir(t, filepath.Join(repoRoot(t), "deploy"), folder)
	entries, err := filepath.Glob(filepath.Join(folder, "*.env"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("the copy holds a file of values: %v, %v", entries, err)
	}
	if values {
		storeCheckValues(t, folder, exampleOf(t, folder))
	}
	return folder
}

func exampleOf(t *testing.T, folder string) string {
	t.Helper()
	example, err := os.ReadFile(filepath.Join(folder, "public.env.example"))
	if err != nil {
		t.Fatal(err)
	}
	return string(example)
}

func removeCheckValuesWhenDone(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		if out, err := docker(30*time.Second, "config", "rm", checkValuesName); err != nil {
			t.Errorf("removing the config %s: %v\n%s", checkValuesName, err, out)
		}
	})
}

// storeCheckValues stores values with the copy's deploy/scripts/values, as a
// person does.
func storeCheckValues(t *testing.T, folder, content string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(folder, "scripts", "values"), checkEnvironment, "set")
	cmd.Dir = repoRoot(t)
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("values %s set: %v\n%s", checkEnvironment, err, out)
	}
	removeCheckValuesWhenDone(t)
}

// createCheckValues stores a file of values as it is, with no check, so that a
// fault in the stored values can be made.
func createCheckValues(t *testing.T, content string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "config", "create", checkValuesName, "-")
	cmd.Stdin = strings.NewReader(content)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("creating the config %s: %v\n%s", checkValuesName, err, out)
	}
	removeCheckValuesWhenDone(t)
}

// deployCheck runs the copy's deploy script for the environment check. The
// environment it is run in holds a value of the file as well, to show that
// the script does not read it from there.
func deployCheck(t *testing.T, folder string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(folder, "scripts", "deploy"), checkEnvironment)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), "IMAGE_TAG=checktag",
		"SITE_HOST=from-the-shell.example.test", "SITE_DNS_RECORD=manual", "SITE_DNS_ZONE=example.test",
		"SITE_CLIENT_ID=from-the-shell", "SITE_ADMIN_EMAIL=shell@example.test", "SITE_ALLOWED_EMAILS=shell@example.test")
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func requireNonZeroExit(t *testing.T, err error, out string) {
	t.Helper()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("deploy error = %v, want a non-zero exit\n%s", err, out)
	}
}

// requireNothingOfCheck fails if the stack of the environment check has any
// trace: its data or edge network, a stack whose name begins with it, or its
// lock.
func requireNothingOfCheck(t *testing.T, when string) {
	t.Helper()
	for _, network := range []string{checkStack + "_default", checkStack + "_edge"} {
		if _, err := docker(30*time.Second, "network", "inspect", network); err == nil {
			t.Errorf("the network %s exists %s", network, when)
		}
	}
	for _, name := range strings.Fields(mustDocker(t, "stack", "ls", "--format", "{{.Name}}")) {
		if strings.HasPrefix(name, checkStack) {
			t.Errorf("the stack %s exists %s", name, when)
		}
	}
	requireNoConfig(t, lockConfig(checkEnvironment), when)
}

func checkSecretName(name string) string { return checkStack + "_" + name }

// requireNoCheckSecrets fails the test if a secret of the check environment
// exists before it starts: it is not this test's.
func requireNoCheckSecrets(t *testing.T) {
	t.Helper()
	for _, name := range checkSecrets {
		if _, err := docker(30*time.Second, "secret", "inspect", checkSecretName(name)); err == nil {
			t.Fatalf("the secret %s exists before the test", checkSecretName(name))
		}
	}
}

func createCheckSecret(t *testing.T, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "secret", "create", checkSecretName(name), "-")
	cmd.Stdin = strings.NewReader("throwaway")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("creating the secret %s: %v\n%s", checkSecretName(name), err, out)
	}
	t.Cleanup(func() {
		if out, err := docker(30*time.Second, "secret", "rm", checkSecretName(name)); err != nil {
			t.Errorf("removing the secret %s: %v\n%s", checkSecretName(name), err, out)
		}
	})
}

// A public deploy whose secrets are missing names them and runs nothing.
func TestPublicDeployWithSecretsMissingNamesThemAndRunsNothing(t *testing.T) {
	requireNoCheckSecrets(t)
	requireNothingOfCheck(t, "before the test")
	folder := checkFolder(t, true)

	const existing = "database_password"
	createCheckSecret(t, existing)

	out, err := deployCheck(t, folder)
	requireNonZeroExit(t, err, out)
	for _, name := range checkSecrets {
		named := strings.Contains(out, checkSecretName(name))
		if name == existing && named {
			t.Errorf("the output names %s, which exists:\n%s", checkSecretName(name), out)
		}
		if name != existing && !named {
			t.Errorf("the output does not name the missing %s:\n%s", checkSecretName(name), out)
		}
	}
	requireNothingOfCheck(t, "after a deploy that stopped at once")
}

// Criterion 18, with nothing stored: the refusal names the command that stores
// values, and a file of values beside the script, which an older deploy would
// have read, changes nothing.
func TestPublicDeployWithNoValuesNamesTheSetCommandAndRunsNothing(t *testing.T) {
	requireNothingOfCheck(t, "before the test")
	folder := checkFolder(t, false)
	example := exampleOf(t, folder)
	if err := os.WriteFile(filepath.Join(folder, checkEnvironment+".env"), []byte(example), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := deployCheck(t, folder)
	requireNonZeroExit(t, err, out)
	if !strings.Contains(out, "values "+checkEnvironment+" set") {
		t.Errorf("the output does not name the command `values %s set`:\n%s", checkEnvironment, out)
	}
	requireNothingOfCheck(t, "after a deploy that stopped at once")
}

// Criterion 18, with values that lack a value. Every secret is made, so that
// the value is the only fault.
func TestPublicDeployWithAValueMissingNamesItAndRunsNothing(t *testing.T) {
	requireNoCheckSecrets(t)
	for _, name := range checkSecrets {
		createCheckSecret(t, name)
	}
	variables := []string{"SITE_HOST", "SITE_DNS_ZONE", "SITE_CLIENT_ID", "SITE_ADMIN_EMAIL", "SITE_ALLOWED_EMAILS"}
	example := exampleOf(t, filepath.Join(repoRoot(t), "deploy"))
	rewrite := func(variable, line string) string {
		lines := strings.Split(example, "\n")
		var out []string
		for _, l := range lines {
			switch {
			case !strings.HasPrefix(l, variable+"="):
				out = append(out, l)
			case line != "":
				out = append(out, line)
			}
		}
		return strings.Join(out, "\n")
	}
	run := func(t *testing.T, variable, content string) {
		t.Helper()
		requireNothingOfCheck(t, "before the test")
		folder := checkFolder(t, false)
		createCheckValues(t, content)
		out, err := deployCheck(t, folder)
		requireNonZeroExit(t, err, out)
		// The deploy's report of itself lists every value; it is not the refusal.
		var refusal []string
		for _, line := range strings.Split(out, "\n") {
			if !strings.Contains(line, "deploy: report: ") {
				refusal = append(refusal, line)
			}
		}
		named := strings.Join(refusal, "\n")
		if !strings.Contains(named, variable) {
			t.Errorf("the output does not name %s:\n%s", variable, out)
		}
		for _, other := range variables {
			if other != variable && strings.Contains(named, other) {
				t.Errorf("the output names %s, which is set:\n%s", other, out)
			}
		}
		requireNothingOfCheck(t, "after a deploy that stopped at once")
	}
	for _, variable := range variables {
		t.Run("without "+variable, func(t *testing.T) { run(t, variable, rewrite(variable, "")) })
	}
	// Written but empty, a value is as good as missing, except the list of
	// emails, which may be empty as a choice.
	for _, variable := range slices.DeleteFunc(slices.Clone(variables), func(v string) bool { return v == "SITE_ALLOWED_EMAILS" }) {
		t.Run("empty "+variable, func(t *testing.T) { run(t, variable, rewrite(variable, variable+"=")) })
	}
}

// Criterion 14 and 15 against the swarm: set stores, show prints back what was
// stored, a second set replaces it, and a refused set leaves what is stored.
func TestValuesStoredInTheSwarm(t *testing.T) {
	folder := checkFolder(t, false)
	example := exampleOf(t, folder)
	values := filepath.Join(folder, "scripts", "values")
	runValues := func(stdin string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, values, args...)
		cmd.Dir = repoRoot(t)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		return string(out), err
	}

	if _, err := runValues("", checkEnvironment, "show"); err == nil {
		t.Error("show with nothing stored exited 0")
	}
	storeCheckValues(t, folder, example)
	if got, err := runValues("", checkEnvironment, "show"); err != nil || got != example {
		t.Errorf("show: %v, %q; want exactly what was stored", err, got)
	}
	changed := strings.Replace(example, "SITE_ADMIN_EMAIL=admin@example.com", "SITE_ADMIN_EMAIL=another $HOME *", 1)
	if _, err := runValues(changed, checkEnvironment, "set"); err != nil {
		t.Fatalf("a second set: %v", err)
	}
	if got, err := runValues("", checkEnvironment, "show"); err != nil || got != changed {
		t.Errorf("show after a second set: %v, %q; want %q", err, got, changed)
	}
	broken := strings.Replace(changed, "SITE_HOST=", "SITE_HOST=\"", 1)
	if _, err := runValues(broken, checkEnvironment, "set"); err == nil {
		t.Error("a value with a quote was stored")
	}
	if got, err := runValues("", checkEnvironment, "show"); err != nil || got != changed {
		t.Errorf("show after a refused set: %v, %q; want what was stored before", err, got)
	}
	requireNoConfig(t, lockConfig(checkEnvironment), "after the commands")
	for _, command := range []string{"set", "show"} {
		if _, err := runValues(example, "local", command); err == nil {
			t.Errorf("%s for local was not refused", command)
		}
	}
}
