//go:build staging

package stagingcheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests run the deploy script of a temporary copy of deploy/ for tags
// that no image holds, so that it stops at its first check, before it changes
// anything. Every image they make is a tag of their own, removed afterwards.

// imageCheckFolder is checkFolder with a Dockerfile.caddy of its own, so that
// Caddy's tag is not one any real image holds, and the tag Caddy's image has.
func imageCheckFolder(t *testing.T, values bool) (folder, caddyTag string) {
	t.Helper()
	folder = checkFolder(t, values)
	random, err := randomHex(8)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "Dockerfile.caddy")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, []byte("\n# a line of this test: "+random+"\n")...)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return folder, hex.EncodeToString(sum[:])[:12]
}

func randomTag(t *testing.T) string {
	t.Helper()
	random, err := randomHex(6)
	if err != nil {
		t.Fatal(err)
	}
	return "imgcheck" + random
}

// deployNamed runs the copy's deploy script for an environment and a tag.
func deployNamed(t *testing.T, folder, environment, tag string, extraEnv ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(folder, "scripts", "deploy"), environment)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), "IMAGE_TAG="+tag)
	cmd.Env = append(cmd.Env, extraEnv...)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func registryPrefix(t *testing.T, folder string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(folder, "registry"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(body)) + "/"
}

// publicImageNames are the four images of a public deploy, in full.
func publicImageNames(prefix, tag, caddyTag string) (backend, frontend, deployer, caddy string) {
	return prefix + "nommie-backend:" + tag, prefix + "nommie-frontend:" + tag,
		prefix + "nommie-deployer:" + tag, prefix + "nommie-caddy:" + caddyTag
}

// Criterion 10: a public deploy names every missing image in full, the
// deployer's among them, with the prefix of deploy/registry, beside the
// missing secrets, and creates nothing.
func TestPublicDeployNamesMissingImagesBesideSecrets(t *testing.T) {
	requireNoCheckSecrets(t)
	requireNothingOfCheck(t, "before the test")
	for name, registry := range map[string]string{
		"the registry file as it is": "",
		"another registry file":      "registry.example.invalid/some-owner\n",
	} {
		t.Run(name, func(t *testing.T) {
			folder, caddyTag := imageCheckFolder(t, true)
			if registry != "" {
				if err := os.WriteFile(filepath.Join(folder, "registry"), []byte(registry), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			prefix := registryPrefix(t, folder)
			tag := randomTag(t)
			// A prefix in the caller's environment is not the deploy's.
			out, err := deployNamed(t, folder, checkEnvironment, tag, "IMAGE_PREFIX=from-the-caller.example.test/")
			requireNonZeroExit(t, err, out)
			backend, frontend, deployer, caddy := publicImageNames(prefix, tag, caddyTag)
			for _, image := range []string{backend, frontend, deployer, caddy} {
				if !strings.Contains(out, image) {
					t.Errorf("the output does not name %s:\n%s", image, out)
				}
			}
			for _, secret := range checkSecrets {
				if !strings.Contains(out, checkSecretName(secret)) {
					t.Errorf("the output does not name the missing %s:\n%s", checkSecretName(secret), out)
				}
			}
			for _, not := range []string{"from-the-caller", "nommie-fakeidp", "postgres:"} {
				if strings.Contains(out, not) {
					t.Errorf("the output names %q, which a public deploy does not look for:\n%s", not, out)
				}
			}
			requireNothingOfCheck(t, "after a deploy that stopped at once")
		})
	}
}

// Criterion 10: only the images that are missing are named.
func TestPublicDeployNamesOnlyTheImagesMissing(t *testing.T) {
	requireNoCheckSecrets(t)
	requireNothingOfCheck(t, "before the test")
	// Any image will do as one present, so the one local staging runs: a
	// base image such as busybox may be only in BuildKit's cache, not in
	// Docker's own store.
	present := "nommie-backend:" + backendTag(t)
	for missing := range 4 {
		t.Run([]string{"backend", "frontend", "deployer", "caddy"}[missing], func(t *testing.T) {
			folder, caddyTag := imageCheckFolder(t, true)
			prefix := registryPrefix(t, folder)
			tag := randomTag(t)
			backend, frontend, deployer, caddy := publicImageNames(prefix, tag, caddyTag)
			images := []string{backend, frontend, deployer, caddy}
			for i, image := range images {
				if i == missing {
					continue
				}
				mustDocker(t, "tag", present, image)
				t.Cleanup(func() {
					if out, err := docker(30*time.Second, "rmi", image); err != nil {
						t.Errorf("removing the tag %s: %v\n%s", image, err, out)
					}
				})
			}
			out, err := deployNamed(t, folder, checkEnvironment, tag)
			requireNonZeroExit(t, err, out)
			for i, image := range images {
				if named := strings.Contains(out, image); named != (i == missing) {
					t.Errorf("image %s: named %v, missing %v:\n%s", image, named, i == missing, out)
				}
			}
			requireNothingOfCheck(t, "after a deploy that stopped at once")
		})
	}
}

// Criterion 10: on local the deployer and the fake provider are looked for,
// under names with no prefix, whatever prefix the caller had set.
func TestLocalDeployNamesImagesWithNoPrefix(t *testing.T) {
	folder, caddyTag := imageCheckFolder(t, false)
	tag := randomTag(t)
	out, err := deployNamed(t, folder, "local", tag, "IMAGE_PREFIX=from-the-caller.example.test/")
	requireNonZeroExit(t, err, out)
	for _, image := range []string{
		"nommie-backend:" + tag, "nommie-frontend:" + tag, "nommie-fakeidp:" + tag, "nommie-deployer:" + tag,
		"nommie-caddy:" + caddyTag,
	} {
		if !strings.Contains(out, image) {
			t.Errorf("the output does not name %s:\n%s", image, out)
		}
	}
	prefix := registryPrefix(t, folder)
	for _, not := range []string{"/nommie-", "from-the-caller", strings.TrimSuffix(prefix, "/"), "postgres:"} {
		if strings.Contains(out, not) {
			t.Errorf("the output holds %q; local images have no prefix and Postgres is not looked for:\n%s", not, out)
		}
	}
}

// Criterion 1, on every pull request: the images local staging runs, the
// deployer's among them, carry the source label. The release test checks the
// same of a --public build.
func TestRunningImagesCarryTheSourceLabel(t *testing.T) {
	const want = "https://github.com/robpatriot/nommie"
	tag := backendTag(t)
	caddy := strings.TrimSpace(mustDocker(t, "service", "inspect", caddyService,
		"--format", "{{.Spec.TaskTemplate.ContainerSpec.Image}}"))
	caddy, _, _ = strings.Cut(caddy, "@")
	for _, image := range []string{"nommie-backend:" + tag, "nommie-frontend:" + tag, "nommie-fakeidp:" + tag, "nommie-deployer:" + tag, caddy} {
		got := strings.TrimSpace(mustDocker(t, "image", "inspect", image,
			"--format", `{{index .Config.Labels "org.opencontainers.image.source"}}`))
		if got != want {
			t.Errorf("%s has the source label %q, want %q", image, got, want)
		}
	}
}
