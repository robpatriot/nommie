package deployscripts_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const day = 24 * time.Hour

// build is a front-end build: assets maps an asset's name to its contents.
type build struct {
	index  string
	assets map[string]string
}

// pubEnv is a place to publish into: the script, and a site folder.
type pubEnv struct {
	t      *testing.T
	script string
	site   string
	home   string
}

func newPubEnv(t *testing.T) *pubEnv {
	t.Helper()
	root := t.TempDir()
	return &pubEnv{
		t:      t,
		script: installScript(t, root, "publish"),
		site:   filepath.Join(root, "site"),
		home:   filepath.Join(root, "home"),
	}
}

func (e *pubEnv) write(path, body string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// folder writes a build into a new folder and returns its path.
func (e *pubEnv) folder(b build) string {
	e.t.Helper()
	dir := filepath.Join(e.t.TempDir(), "dist")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		e.t.Fatal(err)
	}
	e.write(filepath.Join(dir, "index.html"), b.index)
	for name, body := range b.assets {
		e.write(filepath.Join(dir, "assets", name), body)
	}
	return dir
}

// publish runs the script with the system sh.
func (e *pubEnv) publish(dir string) result {
	e.t.Helper()
	return run(e.t.TempDir(), baseEnv(e.home), "", "sh", e.script, dir, e.site)
}

func (e *pubEnv) mustPublish(dir string) {
	e.t.Helper()
	res := e.publish(dir)
	if res.code != 0 {
		e.t.Fatalf("publish exit %d: %s", res.code, res.stderr)
	}
}

// age sets the modification time of the named files (relative to the site
// folder), or of every file under it when none is named, to that long ago.
func (e *pubEnv) age(d time.Duration, names ...string) {
	e.t.Helper()
	when := time.Now().Add(-d)
	if len(names) == 0 {
		err := filepath.WalkDir(e.site, func(p string, de fs.DirEntry, err error) error {
			if err != nil || de.IsDir() {
				return err
			}
			return os.Chtimes(p, when, when)
		})
		if err != nil {
			e.t.Fatal(err)
		}
		return
	}
	for _, n := range names {
		if err := os.Chtimes(filepath.Join(e.site, n), when, when); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *pubEnv) asset(name string) string { return filepath.Join("assets", name) }

func (e *pubEnv) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(e.site, rel))
	return err == nil
}

func (e *pubEnv) read(rel string) string {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.site, rel))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

// wantAssets checks that every asset of b is in the site with b's contents.
func (e *pubEnv) wantAssets(b build) {
	e.t.Helper()
	for name, body := range b.assets {
		if !e.exists(e.asset(name)) {
			e.t.Errorf("asset %s is missing", name)
		} else if got := e.read(e.asset(name)); got != body {
			e.t.Errorf("asset %s = %q, want %q", name, got, body)
		}
	}
}

func (e *pubEnv) wantGone(names ...string) {
	e.t.Helper()
	for _, n := range names {
		if e.exists(e.asset(n)) {
			e.t.Errorf("asset %s is still there", n)
		}
	}
}

func (e *pubEnv) wantThere(names ...string) {
	e.t.Helper()
	for _, n := range names {
		if !e.exists(e.asset(n)) {
			e.t.Errorf("asset %s is gone", n)
		}
	}
}

// files lists every file under the site folder, sorted.
func (e *pubEnv) files() []string {
	e.t.Helper()
	var out []string
	err := filepath.WalkDir(e.site, func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(e.site, p)
		out = append(out, rel)
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

var (
	buildA = build{index: "<html>A</html>", assets: map[string]string{
		"app-a1.js": "console.log('a1')", "style-a2.css": "a2 {}", "logo-a3.svg": "<svg a3/>",
	}}
	buildB = build{index: "<html>B</html>", assets: map[string]string{
		"app-b1.js": "console.log('b1')", "style-b2.css": "b2 {}",
	}}
	buildC = build{index: "<html>C</html>", assets: map[string]string{
		"app-c1.js": "console.log('c1')",
	}}
)

func names(b build) []string {
	var out []string
	for n := range b.assets {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func TestPublishSecondBuildKeepsEveryAsset(t *testing.T) {
	t.Parallel()
	e := newPubEnv(t)
	e.mustPublish(e.folder(buildA))
	if got := e.read("index.html"); got != buildA.index {
		t.Errorf("index.html = %q, want A's %q", got, buildA.index)
	}
	e.wantAssets(buildA)
	e.mustPublish(e.folder(buildB))
	if got := e.read("index.html"); got != buildB.index {
		t.Errorf("index.html = %q, want B's %q", got, buildB.index)
	}
	e.wantAssets(buildA)
	e.wantAssets(buildB)
}

// replacedThenPublished publishes A, ages every file 60 days and publishes B.
func replacedThenPublished(e *pubEnv) {
	e.mustPublish(e.folder(buildA))
	e.age(60 * day)
	e.mustPublish(e.folder(buildB))
}

func TestPublishThirtyDaysCountFromReplacementNotFromPublishing(t *testing.T) {
	t.Parallel()
	e := newPubEnv(t)
	replacedThenPublished(e)
	e.wantThere(names(buildA)...)
	e.wantThere(names(buildB)...)
}

func TestPublishRemovesReplacedAssetsAfterThirtyDays(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		age  time.Duration
		gone bool
	}{
		{"31 days", 31 * day, true},
		{"29 days", 29 * day, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newPubEnv(t)
			replacedThenPublished(e)
			e.age(tc.age, prefixed("assets/", names(buildA))...)
			e.mustPublish(e.folder(buildC))
			if tc.gone {
				e.wantGone(names(buildA)...)
			} else {
				e.wantThere(names(buildA)...)
			}
			e.wantThere(names(buildB)...)
			e.wantThere(names(buildC)...)
		})
	}
}

func prefixed(p string, in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = p + s
	}
	return out
}

func TestPublishSharedAssetIsNeverRemoved(t *testing.T) {
	t.Parallel()
	a := build{index: "A", assets: map[string]string{"shared.js": "shared", "a-only.js": "a"}}
	b := build{index: "B", assets: map[string]string{"shared.js": "shared", "b-only.js": "b"}}
	e := newPubEnv(t)
	e.mustPublish(e.folder(a))
	e.age(60 * day)
	e.mustPublish(e.folder(b))
	e.age(60 * day)
	e.mustPublish(e.folder(b))
	e.wantThere("shared.js", "b-only.js")
	e.wantAssets(b)
}

func TestPublishRollbackIsWholeAndCurrent(t *testing.T) {
	t.Parallel()
	e := newPubEnv(t)
	dirA := e.folder(buildA)
	e.mustPublish(dirA)
	e.mustPublish(e.folder(buildB))
	e.mustPublish(dirA)
	if got := e.read("index.html"); got != buildA.index {
		t.Errorf("index.html = %q, want %q", got, buildA.index)
	}
	e.wantAssets(buildA)
	e.age(60 * day)
	e.mustPublish(e.folder(buildC))
	e.wantAssets(buildA)
	e.wantAssets(buildC)
	// A was replaced just now, so its files are dated now.
	for _, n := range names(buildA) {
		info, err := os.Stat(filepath.Join(e.site, e.asset(n)))
		if err != nil {
			t.Fatal(err)
		}
		if age := time.Since(info.ModTime()); age > day {
			t.Errorf("asset %s is dated %v ago, want just now", n, age)
		}
	}
	// B was replaced before the aging, so its own files are removed.
	e.wantGone(names(buildB)...)
}

func TestPublishFailureLeavesSiteAsItWas(t *testing.T) {
	t.Parallel()
	e := newPubEnv(t)
	e.mustPublish(e.folder(buildA))
	e.age(400 * day)
	before := e.files()
	dir := e.folder(buildB)
	if err := os.Remove(filepath.Join(dir, "index.html")); err != nil {
		t.Fatal(err)
	}
	res := e.publish(dir)
	if res.code == 0 {
		t.Errorf("exit 0, want non-zero")
	}
	if got := e.read("index.html"); got != buildA.index {
		t.Errorf("index.html = %q, want %q", got, buildA.index)
	}
	if after := e.files(); !slices.Equal(before, after) {
		t.Errorf("files = %v, want %v", after, before)
	}
	e.wantAssets(buildA)
}
