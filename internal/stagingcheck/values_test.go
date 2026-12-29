//go:build staging

package stagingcheck

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// deploy/scripts/values against a real swarm, for an environment named check,
// so that no real environment's values are touched: show prints back exactly
// what was stored, a second set replaces it, and a refused one leaves it.
func TestValuesAndSecretsOfAPublicEnvironment(t *testing.T) {
	const environment, config = "check", "nommie-check_values"
	requireNoConfig(t, config, "before the test")
	if t.Failed() {
		t.FailNow()
	}
	t.Cleanup(func() { _, _ = docker(30*time.Second, "config", "rm", config) })
	deploy := filepath.Join(repoRoot(t), "deploy")
	b, err := os.ReadFile(filepath.Join(deploy, "public.env.example"))
	if err != nil {
		t.Fatal(err)
	}
	example := string(b)
	values := func(stdin, command string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(deploy, "scripts", "values"), environment, command)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		return string(out), err
	}

	const email = "SITE_ADMIN_EMAIL=admin@example.com"
	if !strings.Contains(example, email) {
		t.Fatalf("the example has no line %s to change", email)
	}
	changed := strings.Replace(example, email, "SITE_ADMIN_EMAIL=another $HOME *", 1)
	for _, content := range []string{example, changed} {
		if _, err := values(content, "set"); err != nil {
			t.Fatalf("set: %v", err)
		}
		if got, err := values("", "show"); err != nil || got != content {
			t.Errorf("show: %v, %q; want exactly what was stored, %q", err, got, content)
		}
	}
	if _, err := values(strings.Replace(changed, "SITE_HOST=", "SITE_HOST=\"", 1), "set"); err == nil {
		t.Error("a value with a quote was stored")
	}
	if got, err := values("", "show"); err != nil || got != changed {
		t.Errorf("show after a refused set: %v, %q; want what was stored before", err, got)
	}
	requireNoConfig(t, lockConfig(environment), "after the commands")

	// A deploy with these values names each secret the swarm lacks, and no
	// other, and makes nothing.
	if _, err := values(example, "set"); err != nil {
		t.Fatalf("set: %v", err)
	}
	const stack = "nommie-" + environment
	const existing = stack + "_database_password"
	if out, err := docker(30*time.Second, "secret", "create", existing, filepath.Join(deploy, "registry")); err != nil {
		t.Fatalf("creating the secret %s: %v\n%s", existing, err, out)
	}
	t.Cleanup(func() {
		if out, err := docker(30*time.Second, "secret", "rm", existing); err != nil {
			t.Errorf("removing the secret %s: %v\n%s", existing, err, out)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(deploy, "scripts", "deploy"), environment)
	cmd.Env = append(cmd.Environ(), "IMAGE_TAG=checktag")
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("a deploy with secrets missing succeeded:\n%s", out)
	}
	for _, secret := range []string{"database_owner_password", "google_client_secret", "cloudflare_api_token"} {
		if !strings.Contains(string(out), stack+"_"+secret) {
			t.Errorf("the deploy does not name the missing %s:\n%s", secret, out)
		}
	}
	if strings.Contains(string(out), existing) {
		t.Errorf("the deploy names %s, which exists:\n%s", existing, out)
	}
	if stacks := mustDocker(t, "stack", "ls", "--format", "{{.Name}}"); strings.Contains(stacks, stack) {
		t.Errorf("a refused deploy made a stack:\n%s", stacks)
	}
	requireNoConfig(t, lockConfig(environment), "after a refused deploy")
}
