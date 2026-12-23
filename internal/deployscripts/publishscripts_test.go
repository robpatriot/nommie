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
// and pull images read: a registry file that names a fake registry, the
// Dockerfile of Caddy and the scripts they call.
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
	for _, name := range []string{"check-version", "ask-registry", "pull-images"} {
		installScript(t, r.dir, name)
		files = append(files, "deploy/scripts/"+name)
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

// Binding: pull-images and publish-images read the prefix and Dockerfile.caddy
// of their own checkout, so a commit that is not its HEAD is refused.
func TestPullAndPublishImagesNeedTheCheckoutsHead(t *testing.T) {
	t.Parallel()
	p := newPublished(t)
	p.allPresent()
	publish := installFromScripts(t, p.dir, "publish-images")
	pull := p.dir + "/deploy/scripts/pull-images"
	other := p.commit
	p.git(p.dir, "commit", "--quiet", "--allow-empty", "-m", "moves HEAD")
	head := p.git(p.dir, "rev-parse", "HEAD")
	p.onHost(p.images[:]...)

	for name, script := range map[string]string{"pull-images": pull, "publish-images": publish} {
		t.Run(name, func(t *testing.T) {
			if res := run(p.dir, p.env(), "", script, other); res.code != 1 {
				t.Errorf("a commit that is not HEAD: exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			for _, args := range [][]string{nil, {head, "extra"}} {
				if res := run(p.dir, p.env(), "", script, args...); res.code != 2 {
					t.Errorf("args %v: exit %d; want 2", args, res.code)
				}
			}
		})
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

// Criterion 8: in the deployer, whose folder holds no git repository, a commit
// other than the tag its image was built with is refused; the tag it holds
// takes the place of git's HEAD even where there is a repository.
func TestPullImagesAnswersToTheTagItWasBuiltWith(t *testing.T) {
	t.Parallel()
	const built = "0123456789abcdef0123456789abcdef01234567"
	const other = "fedcba9876543210fedcba9876543210fedcba98"
	setup := func(t *testing.T, inRepo bool) (*stage, *fakeRegistry, [4]string) {
		st := newStage(t)
		reg := newFakeRegistry(t)
		addr := hostOf(reg.srv)
		st.write("deploy/registry", addr+"/owner\n", 0o644)
		st.write("deploy/built-from", built+"\n", 0o644)
		var images [4]string
		tags := [4]string{st.caddyTag(), built, built, built}
		for i, n := range imageNames {
			key := "owner/" + n + ":" + tags[i]
			reg.set(key, 200)
			images[i] = addr + "/" + key
		}
		st.eng.set("DOCKER_HAVE", strings.Join(images[:], " "))
		if inRepo {
			r := &repo{tb: t, dir: st.root, tmp: st.tmp, home: st.home}
			r.git(st.root, "init", "--quiet", "-b", "main")
			r.git(st.root, "commit", "--quiet", "--allow-empty", "-m", "head")
		}
		return st, reg, images
	}
	for _, inRepo := range []bool{false, true} {
		t.Run(fmt.Sprintf("in a repository: %v", inRepo), func(t *testing.T) {
			st, reg, images := setup(t, inRepo)
			if res := st.run("", "pull-images", other); res.code != 1 {
				t.Errorf("another commit: exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			if reg.asked() != 0 || len(st.eng.calls("pull")) != 0 {
				t.Errorf("a refused commit asked the registry %d times and pulled %v", reg.asked(), st.eng.calls("pull"))
			}
			if inRepo {
				head := run(st.root, st.env(), "", "git", "rev-parse", "HEAD")
				if res := st.run("", "pull-images", strings.TrimSpace(head.stdout)); res.code != 1 {
					t.Errorf("the repository's HEAD: exit %d, stderr %q; want 1", res.code, res.stderr)
				}
			}
			res := st.run("", "pull-images", built)
			if res.code != 0 {
				t.Fatalf("the tag it was built with: exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			pulls := st.eng.calls("pull")
			if len(pulls) != 4 {
				t.Fatalf("pulls %v; want four", pulls)
			}
			for i, image := range images {
				if !strings.HasSuffix(pulls[i], image) {
					t.Errorf("pull %d is %q; want %s (caddy, front end, deployer, backend in order)", i, pulls[i], image)
				}
			}
		})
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
