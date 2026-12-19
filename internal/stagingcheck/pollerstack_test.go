//go:build staging

package stagingcheck

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// exampleValues reads the variables of deploy/public.env.example.
func exampleValues(t *testing.T, deployDir string) map[string]string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(deployDir, "public.env.example"))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("a line of the example that is not NAME=value: %q", line)
		}
		values[name] = value
	}
	return values
}

// serviceBlock returns the lines of a service in the output of
// `docker stack config`, those indented below its name.
func serviceBlock(t *testing.T, config, service string) string {
	t.Helper()
	var block []string
	in := false
	for _, line := range strings.Split(config, "\n") {
		switch {
		case line == "  "+service+":":
			in = true
		case in && (strings.HasPrefix(line, "    ") || line == ""):
			block = append(block, line)
		case in:
			return strings.Join(block, "\n")
		}
	}
	if !in {
		t.Fatalf("no service %s in:\n%s", service, config)
	}
	return strings.Join(block, "\n")
}

// Criterion 36: the poller of the main stack, rendered for a public
// environment. Needs no swarm.
func TestPollerServiceOfPublicStack(t *testing.T) {
	deployDir := filepath.Join(repoRoot(t), "deploy")
	values := exampleValues(t, deployDir)
	for _, accepts := range []string{values["SITE_ACCEPTS"], "candidates"} {
		t.Run("accepts "+accepts, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "docker", "stack", "config", "-c", "stack.yaml", "-c", "stack.public.yaml")
			cmd.Dir = deployDir
			cmd.Env = cmd.Environ()
			for name, value := range values {
				cmd.Env = append(cmd.Env, name+"="+value)
			}
			cmd.Env = append(cmd.Env,
				"SITE_ACCEPTS="+accepts,
				"IMAGE_PREFIX=registry.example.test/owner/", "IMAGE_TAG=0123abc", "CADDY_TAG=caddytag",
				"BACKEND_REPLICAS=1", "STACK=nommie-staging", "DIFFERENCES=public",
				"CADDYFILE_HASH=hash", "DYNAMIC_DNS_HASH=hash", "GRAFANA_SITE_HASH=hash", "DEPLOY_ENVIRONMENT=staging",
				"POLLER_REPLICAS=1")
			cmd.WaitDelay = 5 * time.Second
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("docker stack config: %v\n%s", err, out)
			}
			block := serviceBlock(t, string(out), "poller")

			if want := "image: registry.example.test/owner/nommie-deployer:0123abc"; !strings.Contains(block, want) {
				t.Errorf("poller lacks %q:\n%s", want, block)
			}
			command := regexp.MustCompile(`(?m)^    command:\n\s+- poll\n\s+- staging$|^    command: \[?poll,? staging\]?$`)
			if !command.MatchString(block) {
				t.Errorf("the poller's command is not `poll staging`:\n%s", block)
			}
			if want := "ACCEPTS: " + accepts; !strings.Contains(block, want) {
				t.Errorf("poller's environment lacks %q:\n%s", want, block)
			}
			if !regexp.MustCompile(`(?m)^\s+(- )?source: /var/run/docker\.sock$`).MatchString(block) ||
				!regexp.MustCompile(`(?m)^\s+target: /var/run/docker\.sock$`).MatchString(block) {
				t.Errorf("poller does not mount /var/run/docker.sock:\n%s", block)
			}
			if !regexp.MustCompile(`(?m)^      replicas: 1$`).MatchString(block) {
				t.Errorf("poller does not have one replica:\n%s", block)
			}
			for _, key := range []string{"ports:", "secrets:"} {
				if regexp.MustCompile(`(?m)^    ` + key).MatchString(block) {
					t.Errorf("poller has %s:\n%s", key, block)
				}
			}
		})
	}
}

// Criterion 37: check-environments fails when a stack.public.yaml gives
// SITE_DEPLOYS or SITE_ACCEPTS a fallback, shown on a copy of the script and
// of deploy/ whose stack.public.yaml is changed; the unchanged copy passes.
func TestCheckEnvironmentsFailsForAFallbackOfThePollerValues(t *testing.T) {
	root := repoRoot(t)
	script, err := os.ReadFile(filepath.Join(root, "scripts", "check-environments"))
	if err != nil {
		t.Fatal(err)
	}
	stack, err := os.ReadFile(filepath.Join(root, "deploy", "stack.public.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, publicStack string) (string, error) {
		t.Helper()
		dir := t.TempDir()
		copyDir(t, filepath.Join(root, "deploy"), filepath.Join(dir, "deploy"))
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "check-environments"), script, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "deploy", "stack.public.yaml"), []byte(publicStack), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(dir, "scripts", "check-environments"))
		cmd.Dir = dir
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	t.Run("unchanged copy passes", func(t *testing.T) {
		if out, err := run(t, string(stack)); err != nil {
			t.Fatalf("check-environments: %v\n%s", err, out)
		}
	})
	for _, name := range []string{"SITE_DEPLOYS", "SITE_ACCEPTS"} {
		t.Run(name+" with a fallback", func(t *testing.T) {
			needle := "${" + name + ":?}"
			if !strings.Contains(string(stack), needle) {
				t.Fatalf("stack.public.yaml does not read %s as %s", name, needle)
			}
			changed := strings.ReplaceAll(string(stack), needle, "${"+name+":-manual}")
			out, err := run(t, changed)
			if err == nil {
				t.Fatalf("check-environments passed with a fallback for %s\n%s", name, out)
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Errorf("exit %v, want 1\n%s", err, out)
			}
		})
	}
}

// Criterion 40: after the deploy of local staging the poller exists and
// wants no replica.
func TestLocalPollerServiceIsIdle(t *testing.T) {
	if got := replicas(t, "nommie-local_poller"); got != "0/0" {
		t.Errorf("nommie-local_poller replicas = %s, want 0/0", got)
	}
}
