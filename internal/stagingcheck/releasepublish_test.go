//go:build staging && release

package stagingcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The registry, pinned by its version and by the digest Docker Hub serves
// for it.
const testRegistryImage = "registry:3.1.4@sha256:41d26afe8fcc6a4207477775043700b6a3af939268b9d5b44b8af9bd6aeef2c0"

const smallImage = "busybox:1.37"

var imageNameList = [4]string{"nommie-caddy", "nommie-frontend", "nommie-deployer", "nommie-backend"}

// regAddress is a registry container on a free port of 127.0.0.1.
type regAddress struct {
	name string
	port string
}

func startRegistry(t *testing.T) *regAddress {
	t.Helper()
	random, err := randomHex(5)
	if err != nil {
		t.Fatal(err)
	}
	name := "nommie-reltest-registry-" + random
	t.Cleanup(func() {
		if out, err := docker(60*time.Second, "rm", "--force", name); err != nil {
			t.Errorf("removing the container %s: %v\n%s", name, err, out)
		}
	})
	mustDocker(t, "run", "--detach", "--name", name, "--env", "REGISTRY_STORAGE_DELETE_ENABLED=true",
		// Port 0, not left out: on Docker Desktop a port left out is given by
		// the desktop's own proxy, which the daemon cannot reach, and one of 0
		// by the daemon, which it can.
		"--publish", "127.0.0.1:0:5000", testRegistryImage)
	out := mustDocker(t, "port", name, "5000/tcp")
	first, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	i := strings.LastIndex(first, ":")
	if i < 0 {
		t.Fatalf("no port in %q", out)
	}
	r := &regAddress{name: name, port: first[i+1:]}
	deadline := time.Now().Add(30 * time.Second)
	for {
		resp, err := http.Get("http://127.0.0.1:" + r.port + "/v2/") //nolint:noctx // a poll with a deadline of its own
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				r.requireDaemonReaches(t)
				return r
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the registry did not answer within 30s: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// requireDaemonReaches fails the test at once, with the reason, when the
// Docker daemon cannot push to the registry although this test can reach it,
// rather than later with a script's error.
func (r *regAddress) requireDaemonReaches(t *testing.T) {
	t.Helper()
	probe := "127.0.0.1:" + r.port + "/probe/probe:1"
	makeImage(t, probe, "probe")
	if out, err := docker(60*time.Second, "push", probe); err != nil {
		t.Fatalf("the Docker daemon cannot push to the registry on 127.0.0.1:%s: %v\n%s", r.port, err, out)
	}
}

const manifestAccept = "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, " +
	"application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json"

// digest asks the registry directly, not through the scripts, for a tag's
// digest. A tag it does not hold is "".
func (r *regAddress) digest(t *testing.T, name, tag string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodHead,
		"http://127.0.0.1:"+r.port+"/v2/"+name+"/manifests/"+tag, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", manifestAccept)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		return resp.Header.Get("Docker-Content-Digest")
	case 404:
		return ""
	}
	t.Fatalf("registry answered %d about %s:%s", resp.StatusCode, name, tag)
	return ""
}

// remove deletes a manifest by digest, which also makes its tags absent.
func (r *regAddress) remove(t *testing.T, name, digest string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete,
		"http://127.0.0.1:"+r.port+"/v2/"+name+"/manifests/"+digest, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("deleting %s@%s: status %d", name, digest, resp.StatusCode)
	}
}

// makeImage tags a new small image, different for each marker, as tag. The
// tag is removed when the test ends; only tags the test made are.
func makeImage(t *testing.T, tag, marker string) {
	t.Helper()
	cid := strings.TrimSpace(mustDocker(t, "create", "--quiet", smallImage, "true"))
	defer func() { _, _ = docker(30*time.Second, "rm", cid) }()
	mustDocker(t, "commit", "--change", "LABEL reltest="+marker, cid, tag)
	forgetTag(t, tag)
}

func forgetTag(t *testing.T, tag string) {
	t.Helper()
	t.Cleanup(func() { _, _ = docker(30*time.Second, "rmi", tag) })
}

// pubRepo is a temporary git repository holding the scripts of publishing and
// a registry file that names a registry on 127.0.0.1.
type pubRepo struct {
	dir      string
	commit   string
	owner    string
	prefix   string // with its closing slash
	caddyTag string
	port     string
}

func newPubRepo(t *testing.T, port string) *pubRepo {
	t.Helper()
	random, err := randomHex(6)
	if err != nil {
		t.Fatal(err)
	}
	p := &pubRepo{dir: t.TempDir(), owner: "reltest" + random, port: port}
	p.prefix = "127.0.0.1:" + port + "/" + p.owner + "/"
	root := repoRoot(t)
	for _, f := range []string{
		"scripts/publish-images", "scripts/publish-version",
		"deploy/scripts/ask-registry", "deploy/scripts/pull-images", "deploy/scripts/check-version",
	} {
		body, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(p.dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.dir, f), body, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dockerfile := []byte("FROM scratch\n# a caddy of this test: " + random + "\n")
	sum := sha256.Sum256(dockerfile)
	p.caddyTag = hex.EncodeToString(sum[:])[:12]
	p.writeRegistry(t, port)
	if err := os.WriteFile(filepath.Join(p.dir, "deploy/Dockerfile.caddy"), dockerfile, 0o644); err != nil {
		t.Fatal(err)
	}
	relGit(t, p.dir, "init", "-b", "main")
	relGit(t, p.dir, "add", "-A")
	relGit(t, p.dir, "commit", "-q", "-m", "first")
	p.commit = strings.TrimSpace(relGit(t, p.dir, "rev-parse", "HEAD"))
	// Whatever the images' names, a test removes only tags it made.
	for _, n := range p.localNames() {
		forgetTag(t, n)
	}
	for _, n := range p.publicNames() {
		forgetTag(t, n)
	}
	return p
}

// writeRegistry names the registry of the working tree, which the scripts
// read; git is not asked.
func (p *pubRepo) writeRegistry(t *testing.T, port string) {
	t.Helper()
	line := "127.0.0.1:" + port + "/" + strings.TrimSuffix(p.owner, "/") + "\n"
	if err := os.WriteFile(filepath.Join(p.dir, "deploy/registry"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (p *pubRepo) tags() [4]string { return [4]string{p.caddyTag, p.commit, p.commit, p.commit} }

func (p *pubRepo) localNames() (out [4]string) {
	for i, n := range imageNameList {
		out[i] = n + ":" + p.tags()[i]
	}
	return out
}

func (p *pubRepo) publicNames() (out [4]string) {
	for i, n := range p.localNames() {
		out[i] = p.prefix + n
	}
	return out
}

// regName is an image's name in the registry, without host.
func (p *pubRepo) regName(i int) string { return p.owner + "/" + imageNameList[i] }

// makeLocal replaces the four local images by new ones, which differ from
// every earlier set.
func (p *pubRepo) makeLocal(t *testing.T, generation string) {
	t.Helper()
	for _, n := range p.localNames() {
		makeImage(t, n, generation+"-"+n)
	}
}

func (p *pubRepo) digests(t *testing.T, r *regAddress) (out [4]string) {
	t.Helper()
	for i := range out {
		out[i] = r.digest(t, p.regName(i), p.tags()[i])
	}
	return out
}

func (p *pubRepo) versionDigests(t *testing.T, r *regAddress, version string) (out [4]string) {
	t.Helper()
	for i := range out {
		out[i] = r.digest(t, p.regName(i), version)
	}
	return out
}

// run runs a script of the repository and returns its output and exit code.
func (p *pubRepo) run(t *testing.T, script string, args ...string) (string, int) {
	t.Helper()
	out, err := relRun(p.dir, relEnv(), 5*time.Minute, filepath.Join(p.dir, script), args...)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out, 0
	case errors.As(err, &exit):
		return out, exit.ExitCode()
	}
	t.Fatalf("%s: %v\n%s", script, err, out)
	return "", -1
}

func (p *pubRepo) publish(t *testing.T) {
	t.Helper()
	if out, code := p.run(t, "scripts/publish-images", p.commit); code != 0 {
		t.Fatalf("publish-images: exit %d\n%s", code, out)
	}
}

// Criteria 8 and 9.
func TestReleasePublishImages(t *testing.T) {
	t.Parallel()
	reg := startRegistry(t)
	p := newPubRepo(t, reg.port)
	p.makeLocal(t, "one")

	if out, code := p.run(t, "scripts/publish-images", p.commit); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	first := p.digests(t, reg)
	for i, d := range first {
		if d == "" {
			t.Fatalf("%s is not in the registry after publishing", p.regName(i))
		}
	}

	// Criterion 8: other images of the same names change nothing.
	p.makeLocal(t, "two")
	if out, code := p.run(t, "scripts/publish-images", p.commit); code != 0 {
		t.Fatalf("second run: exit %d\n%s", code, out)
	}
	if got := p.digests(t, reg); got != first {
		t.Errorf("digests after the second run %v; want %v", got, first)
	}

	// Criterion 9: with one of the four missing, that one alone is pushed.
	before := first
	for i := range imageNameList {
		reg.remove(t, p.regName(i), before[i])
		if d := p.digests(t, reg)[i]; d != "" {
			t.Fatalf("%s is still in the registry after its manifest was deleted: %s", p.regName(i), d)
		}
		p.makeLocal(t, fmt.Sprintf("missing-%d", i))
		if out, code := p.run(t, "scripts/publish-images", p.commit); code != 0 {
			t.Fatalf("with %s missing: exit %d\n%s", p.regName(i), code, out)
		}
		after := p.digests(t, reg)
		for j := range after {
			switch {
			case j == i && (after[j] == "" || after[j] == before[j]):
				t.Errorf("%s: digest %q after its push, was %q; want a new one", p.regName(j), after[j], before[j])
			case j != i && after[j] != before[j]:
				t.Errorf("%s was pushed again: digest %s, was %s", p.regName(j), after[j], before[j])
			}
		}
		before = after
	}
}

const releaseVersion = "v2030.2.1"

// publishedRepo is a repository whose commit's images are in the registry.
func publishedRepo(t *testing.T, reg *regAddress, generation string) *pubRepo {
	t.Helper()
	p := newPubRepo(t, reg.port)
	p.makeLocal(t, generation)
	p.publish(t)
	return p
}

func wantNoVersion(t *testing.T, p *pubRepo, reg *regAddress, version string, except ...int) {
	t.Helper()
	for i, d := range p.versionDigests(t, reg, version) {
		skip := false
		for _, e := range except {
			skip = skip || e == i
		}
		if d != "" && !skip {
			t.Errorf("%s:%s was added (%s)", p.regName(i), version, d)
		}
	}
}

// Criterion 10.
func TestReleasePublishVersion(t *testing.T) {
	t.Parallel()
	reg := startRegistry(t)

	t.Run("tags every image with the commit's digest, and again changes nothing", func(t *testing.T) {
		t.Parallel()
		p := publishedRepo(t, reg, "v")
		commitDigests := p.digests(t, reg)
		for run := range 2 {
			if out, code := p.run(t, "scripts/publish-version", releaseVersion); code != 0 {
				t.Fatalf("run %d: exit %d\n%s", run+1, code, out)
			}
			if got := p.versionDigests(t, reg, releaseVersion); got != commitDigests {
				t.Errorf("run %d: the version's digests %v; want the commit's %v", run+1, got, commitDigests)
			}
		}
		if got := p.digests(t, reg); got != commitDigests {
			t.Errorf("the commit's digests changed to %v from %v", got, commitDigests)
		}
	})

	t.Run("a wrong form is a usage error", func(t *testing.T) {
		t.Parallel()
		p := publishedRepo(t, reg, "form")
		for _, v := range []string{"2030.2.1", "v2030.13.1", "v2030.2.0", "main", "v2030.2.1-rc"} {
			if out, code := p.run(t, "scripts/publish-version", v); code != 2 {
				t.Errorf("version %q: exit %d, want 2\n%s", v, code, out)
			}
		}
		wantNoVersion(t, p, reg, "main")
	})

	for i, name := range imageNameList {
		t.Run(name+" of the commit is not present", func(t *testing.T) {
			t.Parallel()
			p := publishedRepo(t, reg, "absent")
			reg.remove(t, p.regName(i), p.digests(t, reg)[i])
			if out, code := p.run(t, "scripts/publish-version", releaseVersion); code != 1 {
				t.Errorf("exit %d, want 1\n%s", code, out)
			}
			wantNoVersion(t, p, reg, releaseVersion)
		})

		t.Run("the version already names another digest on "+name, func(t *testing.T) {
			t.Parallel()
			p := publishedRepo(t, reg, "other")
			other := p.publicNames()[i]
			otherVersion := strings.TrimSuffix(other, ":"+p.tags()[i]) + ":" + releaseVersion
			makeImage(t, otherVersion, "other-version-"+name)
			mustDocker(t, "push", otherVersion)
			existing := reg.digest(t, p.regName(i), releaseVersion)
			if existing == "" {
				t.Fatal("the other digest was not pushed")
			}
			if out, code := p.run(t, "scripts/publish-version", releaseVersion); code != 1 {
				t.Errorf("exit %d, want 1\n%s", code, out)
			}
			wantNoVersion(t, p, reg, releaseVersion, i)
			if got := reg.digest(t, p.regName(i), releaseVersion); got != existing {
				t.Errorf("%s:%s is now %s, was %s", p.regName(i), releaseVersion, got, existing)
			}
		})

		for _, status := range []int{401, 403, 429, 500} {
			t.Run(fmt.Sprintf("the registry answers %d about the version of %s", status, name), func(t *testing.T) {
				t.Parallel()
				p := publishedRepo(t, reg, "fault")
				target, err := url.Parse("http://127.0.0.1:" + reg.port)
				if err != nil {
					t.Fatal(err)
				}
				proxy := httputil.NewSingleHostReverseProxy(target)
				faulty := "/v2/" + p.regName(i) + "/manifests/" + releaseVersion
				front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == faulty {
						w.WriteHeader(status)
						return
					}
					proxy.ServeHTTP(w, r)
				}))
				defer front.Close()
				_, port, _ := strings.Cut(strings.TrimPrefix(front.URL, "http://"), ":")
				p.writeRegistry(t, port)
				if out, code := p.run(t, "scripts/publish-version", releaseVersion); code != 1 {
					t.Errorf("exit %d, want 1\n%s", code, out)
				}
				wantNoVersion(t, p, reg, releaseVersion)
			})
		}
	}
}

// Criterion 11.
//
// Not parallel: it stops its registry and wants nothing to answer on the
// freed port, which a parallel test's fault proxy could take. go test runs it
// before every parallel test starts.
func TestReleasePullImages(t *testing.T) {
	reg := startRegistry(t)
	p := publishedRepo(t, reg, "pull")
	digests := p.digests(t, reg)

	// Only tags the publishing made are removed: the registry's names.
	for _, n := range p.publicNames() {
		if out, err := docker(30*time.Second, "rmi", n); err != nil {
			t.Fatalf("removing the tag %s: %v\n%s", n, err, out)
		}
	}
	if out, code := p.run(t, "deploy/scripts/pull-images", p.commit); code != 0 {
		t.Fatalf("pull-images: exit %d\n%s", code, out)
	}
	for i, n := range p.publicNames() {
		repoDigests := mustDocker(t, "image", "inspect", "--format", "{{json .RepoDigests}}", n)
		if !strings.Contains(repoDigests, digests[i]) {
			t.Errorf("%s has digests %s; want %s", n, strings.TrimSpace(repoDigests), digests[i])
		}
	}

	mustDocker(t, "stop", reg.name)
	out, code := p.run(t, "deploy/scripts/pull-images", p.commit)
	if code != 0 {
		t.Fatalf("registry stopped, every image on the host: exit %d\n%s", code, out)
	}
	if !regexp.MustCompile(`(?i)go(es|ing) on`).MatchString(out) {
		t.Errorf("the output does not say that it goes on with the images on the host:\n%s", out)
	}

	if o, err := docker(30*time.Second, "rmi", p.publicNames()[3]); err != nil {
		t.Fatalf("removing the tag %s: %v\n%s", p.publicNames()[3], err, o)
	}
	if out, code := p.run(t, "deploy/scripts/pull-images", p.commit); code != 1 {
		t.Errorf("registry stopped, the backend not on the host: exit %d, want 1\n%s", code, out)
	}
}

// buildRun runs scripts/build-images and returns its standard output and error
// apart. The repositories built from have no origin, so every build goes by
// the versions' tags held, which are none.
func buildRun(t *testing.T, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "scripts", "build-images"), append([]string{"--tags-as-held"}, args...)...)
	cmd.Dir = dir
	cmd.Env = relEnv()
	cmd.WaitDelay = 10 * time.Second
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		code = exit.ExitCode()
	default:
		t.Fatalf("build-images: %v", err)
	}
	return out.String(), errOut.String(), code
}

func imageExists(name string) bool {
	_, err := docker(30*time.Second, "image", "inspect", name)
	return err == nil
}

const sourceLabel = "org.opencontainers.image.source"

func wantLabel(t *testing.T, image string) {
	t.Helper()
	got := strings.TrimSpace(mustDocker(t, "image", "inspect", "--format", `{{index .Config.Labels "`+sourceLabel+`"}}`, image))
	if got != "https://github.com/robpatriot/nommie" {
		t.Errorf("%s: label %s = %q", image, sourceLabel, got)
	}
}

// Criteria 13 and 14: real builds, from a copy of the working tree that
// differs from it by a comment in Caddy's Dockerfile, so that Caddy's tag is
// the test's own and its layers come from the build cache when one is warm:
// locally, but not in CI's release-publishing job, which builds nothing first.
func TestReleaseBuildImagesPublic(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	work := t.TempDir()
	relCopyWorkingTree(t, root, work)
	random, err := randomHex(8)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "deploy", "Dockerfile.caddy")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, []byte("\n# a line of this test: "+random+"\n")...)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	// Files that no image may hold: a file of values, which git ignores, and
	// the secrets of development, which lie outside the one folder the
	// deployer's image copies.
	for rel, content := range map[string]string{
		"deploy/staging.env":    "NOT_A_REAL_VALUE=1\n",
		"dev/secrets/a-secret":  "not a real secret\n",
		"dev/secrets/other.env": "NOT_A_REAL_VALUE=2\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(work, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, rel), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	relGit(t, work, "init", "-b", "main")
	relGit(t, work, "add", "-A")
	relGitAt(t, work, commitTime, "commit", "-q", "-m", "first")
	commit := strings.TrimSpace(relGit(t, work, "rev-parse", "HEAD"))
	sum := sha256.Sum256(body)
	caddyTag := hex.EncodeToString(sum[:])[:12]

	registry, err := os.ReadFile(filepath.Join(work, "deploy", "registry"))
	if err != nil {
		t.Fatal(err)
	}
	prefix := strings.TrimSpace(string(registry)) + "/"

	tagsFor := func(tag string) (local, public []string) {
		for _, n := range []string{"nommie-backend", "nommie-frontend", "nommie-deployer", "nommie-fakeidp"} {
			local = append(local, n+":"+tag)
		}
		local = append(local, "nommie-caddy:"+caddyTag)
		for _, n := range []string{
			"nommie-backend:" + tag, "nommie-frontend:" + tag, "nommie-deployer:" + tag, "nommie-caddy:" + caddyTag,
		} {
			public = append(public, prefix+n)
		}
		return local, public
	}
	local, public := tagsFor(commit)
	// Only tags this test makes are removed: they hold its commit or its Caddy.
	for _, n := range append(append([]string{}, local...), public...) {
		forgetTag(t, n)
	}

	// --check on a machine without the images fails, names each one and builds
	// nothing.
	wantCheckNames := func(label string, stderr string, names []string, phrase string) {
		t.Helper()
		for _, n := range names {
			if !strings.Contains(stderr, "build-images: "+n+" "+phrase) {
				t.Errorf("%s: standard error lacks %q:\n%s", label, "build-images: "+n+" "+phrase, stderr)
			}
		}
	}
	_, stderr, code := buildRun(t, work, "--check")
	if code != 1 {
		t.Errorf("--check with no image: exit %d, want 1\n%s", code, stderr)
	}
	wantCheckNames("--check with no image", stderr, local, "is not on this machine")
	_, stderr, code = buildRun(t, work, "--public", "--check")
	if code != 1 {
		t.Errorf("--public --check with no image: exit %d, want 1\n%s", code, stderr)
	}
	wantCheckNames("--public --check with no image", stderr, public, "is not on this machine")
	if strings.Contains(stderr, "fakeidp") {
		t.Errorf("--public --check mentions the fake provider:\n%s", stderr)
	}
	for _, n := range append(append([]string{}, local...), public...) {
		if imageExists(n) {
			t.Errorf("%s exists after --check alone", n)
		}
	}

	// Without --public: the local names, and none of the public ones.
	stdout, stderr, code := buildRun(t, work)
	if code != 0 {
		t.Fatalf("build-images: exit %d\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != commit {
		t.Errorf("standard output %q; want the tag %s alone", stdout, commit)
	}
	for _, n := range local {
		if !imageExists(n) {
			t.Errorf("%s was not built", n)
		} else {
			wantLabel(t, n)
		}
	}
	for _, n := range public {
		if imageExists(n) {
			t.Errorf("%s exists after a build without --public", n)
		}
	}
	// Criterion 13: the backend carries its commit's committer time.
	wantCommitTime(t, "nommie-backend:"+commit)
	// Criterion 2: the deployer holds no file of values and no folder of the
	// secrets of development, though the checkout it was built from had both.
	wantNoSecretsIn(t, "nommie-deployer:"+commit)
	// Criterion 32: and it holds the scripts of polling.
	wantPollerFilesIn(t, "nommie-deployer:"+commit)

	// With --public: the four published images, and not the fake provider.
	stdout, stderr, code = buildRun(t, work, "--public")
	if code != 0 {
		t.Fatalf("build-images --public: exit %d\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != commit {
		t.Errorf("--public: standard output %q; want the tag %s alone", stdout, commit)
	}
	for _, n := range public {
		if !imageExists(n) {
			t.Errorf("%s was not built", n)
		} else {
			wantLabel(t, n)
		}
	}
	wantCommitTime(t, prefix+"nommie-backend:"+commit)
	wantNoSecretsIn(t, prefix+"nommie-deployer:"+commit)
	wantPollerFilesIn(t, prefix+"nommie-deployer:"+commit)
	if imageExists(prefix + "nommie-fakeidp:" + commit) {
		t.Errorf("the fake provider was built under the prefix")
	}
	if strings.Contains(stderr, "fakeidp") {
		t.Errorf("--public mentions the fake provider:\n%s", stderr)
	}

	// --check with every image present passes and prints the tag, as a build does.
	stdout, stderr, code = buildRun(t, work, "--check")
	if code != 0 {
		t.Errorf("--check with every image: exit %d, want 0\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != commit {
		t.Errorf("--check: standard output %q; want the tag %s alone", stdout, commit)
	}
	wantCheckNames("--check", stderr, local, "is already built")
	stdout, stderr, code = buildRun(t, work, "--public", "--check")
	if code != 0 {
		t.Errorf("--public --check with every image: exit %d, want 0\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != commit {
		t.Errorf("--public --check: standard output %q; want the tag %s alone", stdout, commit)
	}
	wantCheckNames("--public --check", stderr, public, "is already built")

	// With every image present, a dirty checkout is still refused by --check,
	// before any image is inspected: one line, naming no image.
	untracked := filepath.Join(work, "untracked.txt")
	if err := os.WriteFile(untracked, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const dirtyLine = "build-images: the checkout has uncommitted changes or untracked files, so it names no image that was built from it"
	for _, args := range [][]string{{"--check"}, {"--public", "--check"}} {
		stdout, stderr, code = buildRun(t, work, args...)
		if code != 1 {
			t.Errorf("%v with an untracked file: exit %d, want 1\n%s", args, code, stderr)
		}
		if strings.TrimSpace(stderr) != dirtyLine {
			t.Errorf("%v with an untracked file: standard error %q; want the single line %q", args, stderr, dirtyLine)
		}
		if strings.TrimSpace(stdout) == commit {
			t.Errorf("%v with an untracked file printed the tag", args)
		}
	}
	if err := os.Remove(untracked); err != nil {
		t.Fatal(err)
	}

	// With one image absent, --check fails naming that one alone, and does not
	// build it.
	if out, err := docker(30*time.Second, "rmi", local[3]); err != nil {
		t.Fatalf("removing the tag %s: %v\n%s", local[3], err, out)
	}
	_, stderr, code = buildRun(t, work, "--check")
	if code != 1 {
		t.Errorf("--check with %s absent: exit %d, want 1\n%s", local[3], code, stderr)
	}
	wantCheckNames("--check with one absent", stderr, []string{local[3]}, "is not on this machine")
	wantCheckNames("--check with one absent", stderr, append(append([]string{}, local[:3]...), local[4]), "is already built")
	if imageExists(local[3]) {
		t.Errorf("%s was built by --check", local[3])
	}

	// --check and --allow-dirty together are a usage error.
	_, stderr, code = buildRun(t, work, "--check", "--allow-dirty")
	if code != 2 {
		t.Errorf("--check --allow-dirty: exit %d, want 2\n%s", code, stderr)
	}

	// --allow-dirty combines with it.
	if err := os.WriteFile(filepath.Join(work, "untracked.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = buildRun(t, work, "--check", "--allow-dirty")
	if code != 2 {
		t.Errorf("--check --allow-dirty with an untracked file: exit %d, want 2\n%s", code, stderr)
	}
	stdout, stderr, code = buildRun(t, work, "--public", "--allow-dirty")
	if code != 0 {
		t.Fatalf("build-images --public --allow-dirty: exit %d\n%s", code, stderr)
	}
	dirty := strings.TrimSpace(stdout)
	if !regexp.MustCompile("^" + commit + `-dirty-\d{8}T\d{6}$`).MatchString(dirty) {
		t.Fatalf("standard output %q; want %s-dirty-<time> alone", stdout, commit)
	}
	_, dirtyPublic := tagsFor(dirty)
	for _, n := range dirtyPublic {
		forgetTag(t, n)
		if !imageExists(n) {
			t.Errorf("%s was not built", n)
		} else {
			wantLabel(t, n)
		}
	}
	// Criterion 13: a build of uncommitted work carries its base commit's time.
	wantCommitTime(t, prefix+"nommie-backend:"+dirty)
}

// commitTime is the committer time of the commits this file makes, in seconds
// since 1970: 2030-01-01T00:00:00Z.
const commitTime = "1893456000"

const commitTimeLabel = "nommie.commit-time"

func wantCommitTime(t *testing.T, image string) {
	t.Helper()
	got := strings.TrimSpace(mustDocker(t, "image", "inspect", "--format", `{{index .Config.Labels "`+commitTimeLabel+`"}}`, image))
	if got != commitTime {
		t.Errorf("%s: label %s = %q, want %s", image, commitTimeLabel, got, commitTime)
	}
}

// wantNoSecretsIn checks that no file of the image has a name ending in .env
// and that it holds no folder dev/secrets.
func wantNoSecretsIn(t *testing.T, image string) {
	t.Helper()
	out, err := docker(2*time.Minute, "run", "--rm", "--entrypoint", "find", image,
		"/", "-xdev", "(", "-name", "*.env", "-o", "-path", "*/dev/secrets", ")", "-print")
	if err != nil {
		t.Fatalf("looking through %s: %v\n%s", image, err, out)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("%s holds files of values or secrets:\n%s", image, out)
	}
}
