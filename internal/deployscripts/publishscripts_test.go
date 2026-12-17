package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installFromScripts copies a script of scripts/ into dir/scripts.
func installFromScripts(t *testing.T, dir, name string) string {
	t.Helper()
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
	p := newPublished(t, true)
	p.allPresent()
	publish := installFromScripts(t, p.dir, "publish-images")
	pull := p.dir + "/deploy/pull-images"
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
	publishIn := func(p *published) result {
		script := installFromScripts(t, p.dir, "publish-images")
		return run(p.dir, p.env(), "", script, p.commit)
	}
	t.Run("all absent: pushed with the backend last", func(t *testing.T) {
		p := newPublished(t, true)
		p.onHost(p.localImages()...)
		if res := publishIn(p); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		pushes := p.dockerCalls("push")
		if len(pushes) != 3 {
			t.Fatalf("pushes %v; want three", pushes)
		}
		for i, image := range p.images {
			if !strings.HasSuffix(pushes[i], image) {
				t.Errorf("push %d is %q; want the push of %s (caddy, front end, backend in order)", i, pushes[i], image)
			}
		}
	})
	t.Run("present ones are left", func(t *testing.T) {
		p := newPublished(t, true)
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
		p := newPublished(t, true)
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
				p := newPublished(t, true)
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

// Criterion 10: a version of the wrong form is a usage error.
func TestPublishVersionBadFormIsAUsageError(t *testing.T) {
	p := newPublished(t, true)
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
