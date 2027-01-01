package deployscripts_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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

// scripts/check-environments fails when stack.public.yaml gives a value of the
// example a fallback. The script's own loop goes over every value.
func TestCheckEnvironmentsFailsForAFallbackOfAnyOtherValue(t *testing.T) {
	t.Parallel()
	out, err := runCheckEnvironmentsOnCopy(t, "stack.public.yaml", func(body string) string {
		return strings.ReplaceAll(body, "${SITE_HOST:?}", "${SITE_HOST:-fallback}")
	})
	wantExitOne(t, out, err)
	if want := "renders without SITE_HOST: it has a fallback"; !strings.Contains(out, want) {
		t.Errorf("the output does not hold %q\n%s", want, out)
	}
}

// It fails when a stack file gives Caddy a DNS value. The stacks then differ
// too, so the fault is looked for by its text.
func TestCheckEnvironmentsFailsWhenAStackNamesADNSValue(t *testing.T) {
	t.Parallel()
	out := checkWithEdit(t, networkEdit{
		"stack.public.yaml", "      SITE_ADDRESS: https://${SITE_HOST:?}\n",
		"      SITE_ADDRESS: https://${SITE_HOST:?}\n      DNS_ZONE: ${SITE_DNS_ZONE:?}\n",
	})
	if want := "stack.public.yaml names SITE_DNS_ZONE"; !strings.Contains(out, want) {
		t.Errorf("the output does not hold %q\n%s", want, out)
	}
}
