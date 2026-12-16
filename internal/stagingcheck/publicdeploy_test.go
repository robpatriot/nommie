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
// a real file of values nor a secret in use.

const (
	checkEnvironment = "check"
	checkStack       = "nommie-check"
)

var checkSecrets = []string{
	"database_owner_password",
	"database_password",
	"google_client_secret",
	"cloudflare_api_token",
}

// checkFolder copies deploy/ without any .env file and, when values is set,
// writes check.env from the example with the lines for which drop returns
// true left out.
func checkFolder(t *testing.T, values bool, drop func(line string) bool) string {
	t.Helper()
	folder := t.TempDir()
	copyDir(t, filepath.Join(repoRoot(t), "deploy"), folder)
	entries, err := filepath.Glob(filepath.Join(folder, "*.env"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("the copy holds a file of values: %v, %v", entries, err)
	}
	if !values {
		return folder
	}
	example, err := os.ReadFile(filepath.Join(folder, "public.env.example"))
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(string(example), "\n") {
		if drop == nil || !drop(line) {
			kept = append(kept, line)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, checkEnvironment+".env"), []byte(strings.Join(kept, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	return folder
}

// deployCheck runs the copy's deploy script for the environment check. The
// environment it is run in holds a value of the file as well, to show that
// the script does not read it from there.
func deployCheck(t *testing.T, folder string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(folder, "deploy"), checkEnvironment)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), "IMAGE_TAG=checktag",
		"SITE_HOST=from-the-shell.example.test", "SITE_DNS_ZONE=example.test", "SITE_DNS_LABEL=shell",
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
// trace: its network, or a stack whose name begins with it.
func requireNothingOfCheck(t *testing.T, when string) {
	t.Helper()
	if _, err := docker(30*time.Second, "network", "inspect", checkStack+"_default"); err == nil {
		t.Errorf("the network %s_default exists %s", checkStack, when)
	}
	for _, name := range strings.Fields(mustDocker(t, "stack", "ls", "--format", "{{.Name}}")) {
		if strings.HasPrefix(name, checkStack) {
			t.Errorf("the stack %s exists %s", name, when)
		}
	}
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

// Criterion 23.
func TestPublicDeployWithSecretsMissingNamesThemAndRunsNothing(t *testing.T) {
	requireNoCheckSecrets(t)
	requireNothingOfCheck(t, "before the test")
	folder := checkFolder(t, true, nil)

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

// Criterion 24, with no file of values.
func TestPublicDeployWithNoFileOfValuesNamesTheFileAndRunsNothing(t *testing.T) {
	requireNothingOfCheck(t, "before the test")
	folder := checkFolder(t, false, nil)

	out, err := deployCheck(t, folder)
	requireNonZeroExit(t, err, out)
	if !strings.Contains(out, checkEnvironment+".env") {
		t.Errorf("the output does not name the file %s.env:\n%s", checkEnvironment, out)
	}
	requireNothingOfCheck(t, "after a deploy that stopped at once")
}

// Criterion 24, with a file that lacks a value. Every secret is made, so that
// the value is the only fault.
func TestPublicDeployWithAValueMissingNamesItAndRunsNothing(t *testing.T) {
	requireNoCheckSecrets(t)
	for _, name := range checkSecrets {
		createCheckSecret(t, name)
	}
	variables := []string{"SITE_HOST", "SITE_DNS_ZONE", "SITE_DNS_LABEL", "SITE_CLIENT_ID", "SITE_ADMIN_EMAIL", "SITE_ALLOWED_EMAILS"}
	for _, variable := range variables {
		t.Run("without "+variable, func(t *testing.T) {
			requireNothingOfCheck(t, "before the test")
			folder := checkFolder(t, true, func(line string) bool { return strings.HasPrefix(line, variable+"=") })
			out, err := deployCheck(t, folder)
			requireNonZeroExit(t, err, out)
			if !strings.Contains(out, variable) {
				t.Errorf("the output does not name %s:\n%s", variable, out)
			}
			for _, other := range variables {
				if other != variable && strings.Contains(out, other) {
					t.Errorf("the output names %s, which is set:\n%s", other, out)
				}
			}
			requireNothingOfCheck(t, "after a deploy that stopped at once")
		})
	}
	// Written but empty, a value is as good as missing, except the list of
	// emails, which may be empty as a choice.
	for _, variable := range slices.DeleteFunc(slices.Clone(variables), func(v string) bool { return v == "SITE_ALLOWED_EMAILS" }) {
		t.Run("empty "+variable, func(t *testing.T) {
			folder := checkFolder(t, true, nil)
			path := filepath.Join(folder, checkEnvironment+".env")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(string(data), "\n")
			for i, line := range lines {
				if strings.HasPrefix(line, variable+"=") {
					lines[i] = variable + "="
				}
			}
			if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := deployCheck(t, folder)
			requireNonZeroExit(t, err, out)
			if !strings.Contains(out, variable) {
				t.Errorf("the output does not name %s:\n%s", variable, out)
			}
			requireNothingOfCheck(t, "after a deploy that stopped at once")
		})
	}
}
