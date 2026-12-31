package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installFromScripts copies a script of scripts/ into dir/scripts, with
// scripts/staging-run-lock beside scripts/staging, which sources it.
func installFromScripts(t *testing.T, dir, name string) string {
	t.Helper()
	if name == "staging" {
		installFromScripts(t, dir, "staging-run-lock")
	}
	body, err := os.ReadFile(filepath.Join("..", "..", "scripts", name))
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "scripts")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, name)
	if err := os.WriteFile(path, body, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

const version = "v2027.3.1"

// published is a repository whose HEAD holds what the scripts that publish
// images read: a registry file that names a fake registry and the Dockerfile of
// Caddy.
type published struct {
	*repo
	reg    *fakeRegistry
	commit string
	keys   [4]string // in the registry: caddy, frontend, deployer, backend
	images [4]string // as named on the host
}

// The images of a public deploy, in the order they are brought and published:
// the backend, whose tag means the others are there, is last.
var imageNames = [4]string{"nommie-caddy", "nommie-frontend", "nommie-deployer", "nommie-backend"}

func newPublished(t *testing.T) *published {
	t.Helper()
	r := newRepo(t)
	r.eng = newEngine(t)
	p := &published{repo: r, reg: newFakeRegistry(t)}
	addr := hostOf(p.reg.srv)

	const dockerfile = "FROM scratch\n# a caddy of this test\n"
	var files []string
	if err := os.MkdirAll(filepath.Join(r.dir, "deploy"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"registry":         addr + "/owner\n",
		"Dockerfile.caddy": dockerfile,
	} {
		if err := os.WriteFile(filepath.Join(r.dir, "deploy", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, "deploy/"+name)
	}
	for _, f := range files {
		r.git(r.dir, "add", f)
	}
	p.commit = r.commit()

	tags := [4]string{hash12(dockerfile), p.commit, p.commit, p.commit}
	for i, n := range imageNames {
		p.keys[i] = "owner/" + n + ":" + tags[i]
		p.images[i] = addr + "/" + p.keys[i]
	}

	// The registry answers for a tag that publish-version has made.
	tagged := filepath.Join(t.TempDir(), "tagged")
	p.reg.setTagged(tagged)
	r.eng.set("DOCKER_TAGGED", tagged)
	p.onHost()
	return p
}

// onHost sets which images the host holds.
func (p *published) onHost(images ...string) {
	p.eng.set("DOCKER_HAVE", strings.Join(images, " "))
}

func (p *published) allPresent() {
	for _, k := range p.keys {
		p.reg.set(k, 200)
	}
}

func (p *published) dockerCalls(verb string) []string { return p.eng.calls(verb + " ") }

func (p *published) localImages() []string {
	var out []string
	for i, n := range imageNames {
		_, tag, _ := strings.Cut(p.keys[i], ":")
		out = append(out, n+":"+tag)
	}
	return out
}

// Binding: publish-images reads the prefix and Dockerfile.caddy of its own
// checkout, so a commit that is not its HEAD is refused.
func TestPublishImagesNeedsTheCheckoutsHead(t *testing.T) {
	t.Parallel()
	p := newPublished(t)
	p.allPresent()
	publish := installFromScripts(t, p.dir, "publish-images")
	other := p.commit
	p.git(p.dir, "commit", "--quiet", "--allow-empty", "-m", "moves HEAD")
	head := p.git(p.dir, "rev-parse", "HEAD")
	p.onHost(p.images[:]...)

	if res := run(p.dir, p.env(), "", publish, other); res.code != 1 {
		t.Errorf("a commit that is not HEAD: exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	for _, args := range [][]string{nil, {head, "extra"}} {
		if res := run(p.dir, p.env(), "", publish, args...); res.code != 2 {
			t.Errorf("args %v: exit %d; want 2", args, res.code)
		}
	}
	if pushes := p.dockerCalls("push"); len(pushes) != 0 {
		t.Errorf("pushed %v; want nothing", pushes)
	}
}

// Decisions: a tag in the registry is written once, only absent permits a
// push, and the backend is written last.
func TestPublishImagesWritesOnlyAbsentTags(t *testing.T) {
	t.Parallel()
	publishIn := func(p *published) result {
		script := installFromScripts(t, p.dir, "publish-images")
		return run(p.dir, p.env(), "", script, p.commit)
	}
	// Criterion 9: four images, in order.
	t.Run("all absent: pushed with the backend last", func(t *testing.T) {
		p := newPublished(t)
		p.onHost(p.localImages()...)
		if res := publishIn(p); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		pushes := p.dockerCalls("push")
		if len(pushes) != 4 {
			t.Fatalf("pushes %v; want four", pushes)
		}
		for i, image := range p.images {
			if !strings.HasSuffix(pushes[i], image) {
				t.Errorf("push %d is %q; want the push of %s (caddy, front end, deployer, backend in order)", i, pushes[i], image)
			}
		}
	})
	t.Run("only the deployer absent: it alone is pushed", func(t *testing.T) {
		p := newPublished(t)
		p.allPresent()
		p.reg.set(p.keys[2], 404)
		p.onHost(p.localImages()...)
		if res := publishIn(p); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		pushes := p.dockerCalls("push")
		if len(pushes) != 1 || !strings.HasSuffix(pushes[0], p.images[2]) {
			t.Errorf("pushes %v; want only the deployer", pushes)
		}
	})
	t.Run("present ones are left", func(t *testing.T) {
		p := newPublished(t)
		p.allPresent()
		p.reg.set(p.keys[1], 404)
		p.onHost(p.localImages()...)
		if res := publishIn(p); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		pushes := p.dockerCalls("push")
		if len(pushes) != 1 || !strings.HasSuffix(pushes[0], p.images[1]) {
			t.Errorf("pushes %v; want only the front end", pushes)
		}
	})
	t.Run("all present: nothing pushed", func(t *testing.T) {
		p := newPublished(t)
		p.allPresent()
		p.onHost(p.localImages()...)
		if res := publishIn(p); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if pushes := p.dockerCalls("push"); len(pushes) != 0 {
			t.Errorf("pushes %v; want none", pushes)
		}
	})
	for i, name := range imageNames {
		for _, status := range []int{401, 403, 429, 500} {
			t.Run(fmt.Sprintf("%s answered %d stops every push", name, status), func(t *testing.T) {
				p := newPublished(t)
				p.onHost(p.localImages()...) // the others are absent, so would be pushed
				p.reg.set(p.keys[i], status)
				if res := publishIn(p); res.code != 1 {
					t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
				}
				if pushes := p.dockerCalls("push"); len(pushes) != 0 {
					t.Errorf("pushes %v; want none", pushes)
				}
			})
		}
	}
}

// Criterion 9: publish-version tags the four images, the backend last, and a
// second run changes nothing.
func TestPublishVersionTagsFourImagesBackendLast(t *testing.T) {
	t.Parallel()
	p := newPublished(t)
	p.allPresent()
	script := installFromScripts(t, p.dir, "publish-version")
	res := run(p.dir, p.env(), "", script, version)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	calls := p.dockerCalls("buildx")
	if len(calls) != 4 {
		t.Fatalf("tagging calls %v; want four", calls)
	}
	for i, key := range p.keys {
		name, _, _ := strings.Cut(key, ":")
		target := hostOf(p.reg.srv) + "/" + name + ":" + version
		if !strings.Contains(calls[i], "--tag "+target) {
			t.Errorf("call %d is %q; want the tag %s (caddy, front end, deployer, backend in order)", i, calls[i], target)
		}
	}
	if res := run(p.dir, p.env(), "", script, version); res.code != 0 {
		t.Fatalf("second run: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if calls := p.dockerCalls("buildx"); len(calls) != 4 {
		t.Errorf("after a second run the tagging calls are %v; want still four", calls)
	}
}

// Criterion 9: a version is refused while the deployer's image of the commit
// is not in the registry, and nothing is tagged.
func TestPublishVersionNeedsTheDeployerImage(t *testing.T) {
	t.Parallel()
	p := newPublished(t)
	p.allPresent()
	p.reg.set(p.keys[2], 404)
	script := installFromScripts(t, p.dir, "publish-version")
	if res := run(p.dir, p.env(), "", script, version); res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if calls := p.dockerCalls("buildx"); len(calls) != 0 {
		t.Errorf("tagging calls %v; want none", calls)
	}
}

// Criterion 10: a version of the wrong form is a usage error.
func TestPublishVersionBadFormIsAUsageError(t *testing.T) {
	t.Parallel()
	p := newPublished(t)
	script := installFromScripts(t, p.dir, "publish-version")
	for _, v := range []string{
		"2027.3.1", "v2027.03.1", "v2027.13.1", "v2027.3.0", "v2027.3",
		"v2027.3.1-rc", "v2027.3.1-beta.1", "main", "v2027.3.01", "v2027.3.1-rc.0", "",
	} {
		if res := run(p.dir, p.env(), "", script, v); res.code != 2 {
			t.Errorf("version %q: exit %d, stderr %q; want 2", v, res.code, res.stderr)
		}
	}
	if res := run(p.dir, p.env(), "", script); res.code != 2 {
		t.Errorf("no argument: exit %d; want 2", res.code)
	}
	if calls := p.dockerCalls("buildx"); len(calls) != 0 {
		t.Errorf("docker buildx called: %v", calls)
	}
}
