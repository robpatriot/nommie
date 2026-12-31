package deployscripts_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// These tests render the stacks with `docker stack config`, which needs the
// Docker CLI but no daemon, so they run here rather than on staging.

// scripts/check-environments passes whatever DEPLOY_STARTED_BY the caller
// has, since the stacks are compared as they render with nothing said.
func TestCheckEnvironmentsPassesWhateverWhoStartedTheDeploy(t *testing.T) {
	// Go replays a passing result unless a file the test opened has changed,
	// and this test runs the script and the stacks in place.
	readFiles(t, repoRoot(t), "scripts/check-environments", "deploy/Dockerfile.upstream", "deploy/postgres.yaml", "deploy/stack.yaml", "deploy/stack.public.yaml", "deploy/stack.local.yaml")
	for _, value := range []string{"", "automatic", "manual", "anything"} {
		t.Run("DEPLOY_STARTED_BY="+value, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(repoRoot(t), "scripts", "check-environments"))
			cmd.Dir = repoRoot(t)
			cmd.Env = environWithGo(t)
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
			"        failure_action: rollback\n    logging: *logging\n\n  poller:",
			"        failure_action: pause\n    logging: *logging\n\n  poller:",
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
				copyTree(t, filepath.Join(repoRoot(t), dir), filepath.Join(root, dir))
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
			cmd.Env = environWithGo(t)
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

// scripts/check-environments fails when a stack.public.yaml gives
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
		copyTree(t, filepath.Join(root, "deploy"), filepath.Join(dir, "deploy"))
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
		cmd.Env = environWithGo(t)
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	t.Run("unchanged copy passes", func(t *testing.T) {
		if out, err := run(t, string(stack)); err != nil {
			t.Fatalf("check-environments: %v\n%s", err, out)
		}
	})
	for _, name := range []string{"SITE_DEPLOYS", "SITE_ACCEPTS", "SITE_POLL_INTERVAL"} {
		t.Run(name+" with a fallback", func(t *testing.T) {
			needle := "${" + name + ":?}"
			if !strings.Contains(string(stack), needle) {
				t.Fatalf("stack.public.yaml does not read %s as %s", name, needle)
			}
			fallback := "manual"
			if name == "SITE_POLL_INTERVAL" {
				fallback = "60"
			}
			changed := strings.ReplaceAll(string(stack), needle, "${"+name+":-"+fallback+"}")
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

// publicExampleValues reads the variables of deploy/public.env.example.
func publicExampleValues(t *testing.T, deployDir string) map[string]string {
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

// The poller of the main stack, rendered for a public environment.
func TestPollerServiceOfPublicStack(t *testing.T) {
	deployDir := filepath.Join(repoRoot(t), "deploy")
	readFiles(t, repoRoot(t), "deploy/postgres.yaml", "deploy/stack.yaml", "deploy/stack.public.yaml")
	values := publicExampleValues(t, deployDir)
	postgres := upstreamImage(t, "postgres")
	for _, accepts := range []string{values["SITE_ACCEPTS"], "candidates"} {
		t.Run("accepts "+accepts, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "docker", "stack", "config", "-c", "postgres.yaml", "-c", "stack.yaml", "-c", "stack.public.yaml")
			cmd.Dir = deployDir
			cmd.Env = cmd.Environ()
			for name, value := range values {
				cmd.Env = append(cmd.Env, name+"="+value)
			}
			cmd.Env = append(cmd.Env,
				"SITE_ACCEPTS="+accepts,
				"SITE_POLL_INTERVAL=120",
				"IMAGE_PREFIX=registry.example.test/owner/", "IMAGE_TAG=0123abc", "CADDY_TAG=caddytag",
				"BACKEND_REPLICAS=1", "STACK=nommie-staging", "DIFFERENCES=public",
				"DEPLOY_ENVIRONMENT=staging",
				"POLLER_REPLICAS=1", "EDGE_SUBNET=192.0.2.0/24",
				"POSTGRES_IMAGE="+postgres)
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
			if !regexp.MustCompile(`(?m)^\s+POLL_INTERVAL: "?120"?$`).MatchString(block) {
				t.Errorf("poller's environment lacks POLL_INTERVAL equal to the stored 120:\n%s", block)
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

// repoRoot is the checkout's root, found from this package's folder.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// copyTree copies the files of src into dst with their modes, leaving out
// files of values, so that a real one is never copied.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if strings.HasSuffix(d.Name(), ".env") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, body, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// readFiles reads the named files, relative to root, so that Go's test cache
// sees them as inputs of the test.
func readFiles(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := os.ReadFile(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
}
