package deployscripts_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// runCheckEnvironmentsOnCopy runs scripts/check-environments on a copy of
// scripts/ and deploy/ in which change has rewritten the named file of
// deploy/, and returns its output and error.
func runCheckEnvironmentsOnCopy(t *testing.T, file string, change func(string) string) (string, error) {
	t.Helper()
	return runCheckEnvironmentsWithChanges(t, map[string]func(string) string{file: change})
}

// runCheckEnvironmentsWithChanges is runCheckEnvironmentsOnCopy with several
// files of deploy/ changed, each by its own function.
func runCheckEnvironmentsWithChanges(t *testing.T, changes map[string]func(string) string) (string, error) {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"scripts", "deploy"} {
		copyTree(t, filepath.Join(repoRoot(t), dir), filepath.Join(root, dir))
	}
	for file, change := range changes {
		path := filepath.Join(root, "deploy", file)
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		changed := change(string(body))
		if changed == string(body) {
			t.Fatalf("the change left deploy/%s as it was", file)
		}
		if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(root, "scripts", "check-environments"))
	cmd.Dir = root
	cmd.Env = environWithGo(t)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func wantExitOne(t *testing.T, out string, err error) {
	t.Helper()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("check-environments: %v, want exit 1\n%s", err, out)
	}
}

// Criterion 15: scripts/check-environments still fails when stack.public.yaml
// renders with any value of the example unset, apart from the two DNS
// values and SITE_BACKENDS, which the stack does not read.
func TestCheckEnvironmentsFailsForAFallbackOfAnyOtherValue(t *testing.T) {
	root := repoRoot(t)
	readFiles(t, root, "scripts/check-environments", "deploy/postgres.yaml", "deploy/stack.yaml", "deploy/stack.public.yaml", "deploy/stack.local.yaml", "deploy/public.env.example")
	unread := []string{recordName, zoneName, "SITE_BACKENDS"}
	for _, name := range exampleVariables(t) {
		if slices.Contains(unread, name) {
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			read := regexp.MustCompile(`\$\{` + name + `:?\?\}`)
			out, err := runCheckEnvironmentsOnCopy(t, "stack.public.yaml", func(body string) string {
				return read.ReplaceAllString(body, "${"+name+":-fallback}")
			})
			if err == nil {
				t.Fatalf("check-environments passed with a fallback for %s\n%s", name, out)
			}
			wantExitOne(t, out, err)
		})
	}
}

// Criterion 15: it fails if a stack file names either of the two DNS values.
func TestCheckEnvironmentsFailsWhenAStackNamesADNSValue(t *testing.T) {
	root := repoRoot(t)
	readFiles(t, root, "scripts/check-environments", "deploy/postgres.yaml", "deploy/stack.yaml", "deploy/stack.public.yaml", "deploy/stack.local.yaml")
	for _, file := range []string{"stack.yaml", "stack.local.yaml", "stack.public.yaml"} {
		for _, name := range []string{recordName, zoneName} {
			t.Run(file+" names "+name, func(t *testing.T) {
				t.Parallel()
				out, err := runCheckEnvironmentsOnCopy(t, file, func(body string) string {
					return body + "\n# " + name + "\n"
				})
				if err == nil {
					t.Fatalf("check-environments passed with %s naming %s\n%s", file, name, out)
				}
				wantExitOne(t, out, err)
			})
		}
	}
	t.Run("stack.public.yaml reads a DNS value for Caddy", func(t *testing.T) {
		t.Parallel()
		out, err := runCheckEnvironmentsOnCopy(t, "stack.public.yaml", func(body string) string {
			return strings.Replace(body, "      SITE_ADDRESS: https://${SITE_HOST:?}\n",
				"      SITE_ADDRESS: https://${SITE_HOST:?}\n      DNS_ZONE: ${SITE_DNS_ZONE:?}\n", 1)
		})
		if err == nil {
			t.Fatalf("check-environments passed with Caddy given the zone\n%s", out)
		}
		wantExitOne(t, out, err)
	})
}
