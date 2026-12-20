//go:build staging

package stagingcheck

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

// Criterion 29: scripts/check-environments passes whatever DEPLOY_STARTED_BY
// the caller has, since the stacks are compared as they render with nothing
// said.
func TestCheckEnvironmentsPassesWhateverWhoStartedTheDeploy(t *testing.T) {
	for _, value := range []string{"", "automatic", "manual", "anything"} {
		t.Run("DEPLOY_STARTED_BY="+value, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(repoRoot(t), "scripts", "check-environments"))
			cmd.Dir = repoRoot(t)
			cmd.Env = cmd.Environ()
			if value != "" {
				cmd.Env = append(cmd.Env, "DEPLOY_STARTED_BY="+value)
			}
			cmd.WaitDelay = 5 * time.Second
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("check-environments: %v\n%s", err, out)
			}
		})
	}
}

// scripts/check-environments fails, naming the service, when a service of
// either main stack does not roll back a failed update, or when the
// backend's rollback does not start a backend before it stops one. It is run
// from a copy of scripts/ and deploy/ with one setting changed: the script
// finds deploy/ beside its own folder.
func TestCheckEnvironmentsRequiresRollbacks(t *testing.T) {
	cases := []struct {
		name, file, from, to, want string
	}{
		{
			"Caddy pauses", "stack.yaml",
			"      - caddy-config:/etc/caddy\n    deploy:\n      update_config:\n        failure_action: rollback\n",
			"      - caddy-config:/etc/caddy\n    deploy:\n      update_config:\n        failure_action: pause\n",
			"caddy does not roll back",
		},
		{
			"the fake identity provider pauses", "stack.local.yaml",
			"        failure_action: rollback\n", "        failure_action: pause\n",
			"fakeidp does not roll back",
		},
		{
			"the backends' rollback stops first", "stack.yaml",
			"      rollback_config:\n        parallelism: 1\n        order: start-first\n",
			"      rollback_config:\n        parallelism: 1\n        order: stop-first\n",
			"backend does not roll back one backend at a time",
		},
		{
			"the backends' rollback replaces two at once", "stack.yaml",
			"      rollback_config:\n        parallelism: 1\n",
			"      rollback_config:\n        parallelism: 2\n",
			"backend does not roll back one backend at a time",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"scripts", "deploy"} {
				copyDir(t, filepath.Join(repoRoot(t), dir), filepath.Join(root, dir))
			}
			path := filepath.Join(root, "deploy", c.file)
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(body), c.from) != 1 {
				t.Fatalf("%s does not hold the setting to change once:\n%s", c.file, c.from)
			}
			if err := os.WriteFile(path, []byte(strings.Replace(string(body), c.from, c.to, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(root, "scripts", "check-environments"))
			cmd.Dir = root
			cmd.WaitDelay = 5 * time.Second
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("check-environments: %v, want exit 1\n%s", err, out)
			}
			if !strings.Contains(string(out), c.want) {
				t.Errorf("check-environments said\n%s\nwant it to say %q", out, c.want)
			}
		})
	}
}
