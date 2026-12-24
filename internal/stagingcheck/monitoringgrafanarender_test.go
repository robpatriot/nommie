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

// renderedServiceLines returns the lines of a service in the output of
// `docker stack config`, whose services are indented by two spaces.
func renderedServiceLines(rendered, service string) []string {
	var block []string
	in := false
	inServices := false
	for _, line := range strings.Split(rendered, "\n") {
		if !strings.HasPrefix(line, " ") && line != "" {
			inServices = line == "services:"
			in = false
			continue
		}
		if !inServices {
			continue
		}
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
			in = strings.TrimSpace(line) == service+":"
			continue
		}
		if in {
			block = append(block, line)
		}
	}
	return block
}

// Criterion 27.
func TestMonitoringGrafanaIsDormantInTheStackFileAlone(t *testing.T) {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GRAFANA_REPLICAS=") && !strings.HasPrefix(e, "STACK=") {
			env = append(env, e)
		}
	}
	env = append(env, "STACK=nommie-production",
		"LOKI_CONFIG_HASH=check", "ALLOY_CONFIG_HASH=check",
		"GRAFANA_CONFIG_HASH=check", "GRAFANA_DATASOURCES_HASH=check",
		"LOKI_IMAGE="+listedImage(t, "loki"), "ALLOY_IMAGE="+listedImage(t, "alloy"),
		"GRAFANA_IMAGE="+listedImage(t, "grafana"))
	cmd := exec.CommandContext(t.Context(), "docker", "stack", "config", "-c", "monitoring.yaml")
	cmd.Dir = filepath.Join(repoRoot(t), "deploy")
	cmd.Env = env
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker stack config -c monitoring.yaml: %v\n%s", err, out)
	}
	block := renderedServiceLines(string(out), "grafana")
	if len(block) == 0 {
		t.Fatalf("the rendered stack has no service grafana:\n%s", out)
	}
	joined := strings.Join(block, "\n")
	if !strings.Contains(joined, "replicas: 0") {
		t.Errorf("Grafana's replicas are not 0 in the rendered stack:\n%s", joined)
	}
	for _, line := range block {
		trimmed := strings.TrimSpace(line)
		if trimmed == "secrets:" {
			t.Errorf("Grafana has a secret in the rendered stack:\n%s", joined)
		}
		if strings.HasPrefix(trimmed, "GF_AUTH_") {
			t.Errorf("Grafana has the variable %q in the rendered stack", trimmed)
		}
	}
}

// Criterion 28: shown on a copy of the script and of deploy/ whose
// monitoring.local.yaml is changed; the unchanged copy passes.
func TestMonitoringCheckEnvironmentsChecksTheLocalDifferences(t *testing.T) {
	root := repoRoot(t)
	script, err := os.ReadFile(filepath.Join(root, "scripts", "check-environments"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, localFile string) (string, error) {
		t.Helper()
		dir := t.TempDir()
		copyDir(t, filepath.Join(root, "deploy"), filepath.Join(dir, "deploy"))
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "check-environments"), script, 0o755); err != nil {
			t.Fatal(err)
		}
		if localFile != "" {
			if err := os.WriteFile(filepath.Join(dir, "deploy", "monitoring.local.yaml"), []byte(localFile), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.CommandContext(t.Context(), filepath.Join(dir, "scripts", "check-environments"))
		cmd.Dir = dir
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	t.Run("the repository as it stands passes", func(t *testing.T) {
		if out, err := run(t, ""); err != nil {
			t.Fatalf("check-environments: %v\n%s", err, out)
		}
	})
	t.Run("a local file that does not render", func(t *testing.T) {
		out, err := run(t, "services: {\n")
		if err == nil {
			t.Fatalf("check-environments passed\n%s", out)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("exit %v, want 1\n%s", err, out)
		}
	})
}
