//go:build staging && monitoring

package stagingcheck

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Criterion 23: check-environments fails when monitoring.yaml does not render
// and when, rendered for production, it holds the word staging. Shown on a
// copy of the script and of deploy/ whose monitoring.yaml is changed; the
// unchanged copy passes.
func TestMonitoringCheckEnvironmentsChecksTheStackFile(t *testing.T) {
	root := repoRoot(t)
	script, err := os.ReadFile(filepath.Join(root, "scripts", "check-environments"))
	if err != nil {
		t.Fatal(err)
	}
	stack := monitoringFile(t, "monitoring.yaml")
	run := func(t *testing.T, monitoringStack string) (string, error) {
		t.Helper()
		dir := t.TempDir()
		copyDir(t, filepath.Join(root, "deploy"), filepath.Join(dir, "deploy"))
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "check-environments"), script, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "deploy", "monitoring.yaml"), []byte(monitoringStack), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		cmd := exec.CommandContext(ctx, filepath.Join(dir, "scripts", "check-environments"))
		cmd.Dir = dir
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	requireExit1 := func(t *testing.T, out string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("check-environments passed\n%s", out)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("exit %v, want 1\n%s", err, out)
		}
		if !strings.Contains(out, "monitoring.yaml") {
			t.Errorf("the failure does not name monitoring.yaml:\n%s", out)
		}
	}

	t.Run("unchanged copy passes", func(t *testing.T) {
		if out, err := run(t, stack); err != nil {
			t.Fatalf("check-environments: %v\n%s", err, out)
		}
	})
	t.Run("a file that does not render", func(t *testing.T) {
		out, err := run(t, "services: {\n")
		requireExit1(t, out, err)
	})
	t.Run("the word staging in the rendered file", func(t *testing.T) {
		needle := "      STACK: ${STACK:?}\n"
		if !strings.Contains(stack, needle) {
			t.Fatalf("monitoring.yaml has no line %q to add to", needle)
		}
		out, err := run(t, strings.Replace(stack, needle, needle+"      NOTE: staging\n", 1))
		requireExit1(t, out, err)
	})
}

// Criterion 25.
func TestMonitoringLokiRetentionIsThirtyDays(t *testing.T) {
	lines := map[string]bool{}
	for _, line := range strings.Split(monitoringFile(t, "loki-config.yaml"), "\n") {
		lines[strings.TrimSpace(line)] = true
	}
	for _, want := range []string{"retention_period: 720h", "retention_enabled: true"} {
		if !lines[want] {
			t.Errorf("deploy/loki-config.yaml has no line %q", want)
		}
	}
}
