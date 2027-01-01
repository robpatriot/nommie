package deployscripts_test

import (
	"context"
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

// scripts/check-environments fails, naming the service, when a service of a
// main stack does not roll back a failed update, or when the backend's rollback
// does not start a backend before it stops one.
func TestCheckEnvironmentsRequiresRollbacks(t *testing.T) {
	for _, c := range []struct {
		name string
		edit networkEdit
		want string
	}{
		{"Caddy pauses", networkEdit{
			"stack.yaml",
			"        failure_action: rollback\n    logging: *logging\n\n  poller:",
			"        failure_action: pause\n    logging: *logging\n\n  poller:",
		}, "caddy does not roll back"},
		{"the backends' rollback stops first", networkEdit{
			"stack.yaml",
			"      rollback_config:\n        parallelism: 1\n        order: start-first\n",
			"      rollback_config:\n        parallelism: 1\n        order: stop-first\n",
		}, "backend does not roll back one backend at a time"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if out := checkWithEdit(t, c.edit); !strings.Contains(out, c.want) {
				t.Errorf("check-environments said\n%s\nwant it to say %q", out, c.want)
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
	accepts := values["SITE_ACCEPTS"]
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "stack", "config", "-c", "postgres.yaml", "-c", "stack.yaml", "-c", "stack.public.yaml")
	cmd.Dir = deployDir
	cmd.Env = cmd.Environ()
	for name, value := range values {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.Env = append(cmd.Env,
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
