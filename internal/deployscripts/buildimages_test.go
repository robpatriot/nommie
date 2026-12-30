package deployscripts_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The programs each image holds.
var (
	biBackend  = []string{"./cmd/healthcheck", "./cmd/migrate", "./cmd/server"}
	biDeployer = []string{"./cmd/deployer"}
	biFakeIDP  = []string{"./cmd/fakeidp"}
)

// biCompile is one run of `go build`.
type biCompile struct {
	args []string
	env  map[string]string
}

func (c biCompile) after(flag string) string {
	if i := slices.Index(c.args, flag); i >= 0 && i+1 < len(c.args) {
		return c.args[i+1]
	}
	return ""
}

func (c biCompile) packages() []string {
	var p []string
	for _, a := range c.args {
		if strings.HasPrefix(a, "./") {
			p = append(p, a)
		}
	}
	slices.Sort(p)
	return p
}

func (b *srBuild) compiled() []biCompile {
	b.t.Helper()
	var all []biCompile
	for _, line := range strings.Split(srRead(b.t, b.compiles), "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "build":
			all = append(all, biCompile{env: map[string]string{}})
		case "arg":
			all[len(all)-1].args = append(all[len(all)-1].args, value)
		case "env":
			name, v, _ := strings.Cut(value, "=")
			all[len(all)-1].env[name] = v
		}
	}
	return all
}

// compiledOf returns the one build that compiles exactly these packages.
func (b *srBuild) compiledOf(packages []string) biCompile {
	b.t.Helper()
	var found []biCompile
	for _, c := range b.compiled() {
		if slices.Equal(c.packages(), packages) {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		b.t.Fatalf("%d builds of %q among %q, want one", len(found), packages, srRead(b.t, b.compiles))
	}
	return found[0]
}

// biBaked is what bake was given.
type biBaked struct {
	binaries, tag string
	args, files   []string
}

func (b *srBuild) bakeSaw() biBaked {
	b.t.Helper()
	var s biBaked
	for _, line := range strings.Split(srRead(b.t, b.baked), "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "GO_BINARIES":
			s.binaries = value
		case "IMAGE_TAG":
			s.tag = value
		case "arg":
			s.args = append(s.args, value)
		case "file":
			s.files = append(s.files, filepath.Clean(value))
		}
	}
	slices.Sort(s.files)
	return s
}

// checkoutFiles lists all the checkout holds outside .git, folders included.
func (b *srBuild) checkoutFiles() []string {
	b.t.Helper()
	var all []string
	err := filepath.WalkDir(b.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		all = append(all, path)
		return nil
	})
	if err != nil {
		b.t.Fatal(err)
	}
	return all
}

// wantNoTemporaries checks that TMPDIR is empty and that the folder bake was
// given, if it ran, is gone.
func (b *srBuild) wantNoTemporaries() {
	b.t.Helper()
	left, err := os.ReadDir(b.tmp)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, e := range left {
		b.t.Errorf("left in TMPDIR: %s", e.Name())
	}
	if dir := b.bakeSaw().binaries; dir != "" {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			b.t.Errorf("GO_BINARIES %s is still there: %v", dir, err)
		}
	}
}

// biLinked splits -ldflags as go does, quotes grouping a word, and returns what
// each -X sets.
func biLinked(flags string) map[string]string {
	var words []string
	word, quote, in := "", rune(0), false
	for _, r := range flags {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && !in && (r == '\'' || r == '"'):
			quote, in = r, true
		case quote == 0 && r == ' ':
			if in {
				words = append(words, word)
			}
			word, in = "", false
		default:
			word, in = word+string(r), true
		}
	}
	if in {
		words = append(words, word)
	}
	set := map[string]string{}
	for i := 0; i+1 < len(words); i++ {
		if words[i] == "-X" {
			name, value, _ := strings.Cut(words[i+1], "=")
			set[name] = value
		}
	}
	return set
}

// wantLinked checks that the backend's programs carry these values, the ones
// bake was given for the labels.
func (b *srBuild) wantLinked(tag, serves, asHeld string, at int) {
	b.t.Helper()
	if got := b.bakeSaw().tag; got != tag {
		b.t.Errorf("IMAGE_TAG = %q, want %q", got, tag)
	}
	linked := biLinked(b.compiledOf(biBackend).after("-ldflags"))
	for name, want := range map[string]string{
		"main.commit":     tag,
		"main.commitTime": strconv.Itoa(srEpoch + at),
		"main.servesFrom": serves,
		"main.tagsAsHeld": asHeld,
	} {
		if linked[name] != want {
			b.t.Errorf("the linker sets %s to %q, want %q", name, linked[name], want)
		}
	}
}

// wantBinaries checks that bake saw these files alone and was allowed to read
// their folder.
func (b *srBuild) wantBinaries(files ...string) {
	b.t.Helper()
	s := b.bakeSaw()
	slices.Sort(files)
	if !slices.Equal(s.files, files) {
		b.t.Errorf("GO_BINARIES held %q while bake ran, want %q", s.files, files)
	}
	if allow := "--allow=fs.read=" + s.binaries; !slices.Contains(s.args, allow) {
		b.t.Errorf("docker %q lacks %s", s.args, allow)
	}
}

// Criteria 3 and 5 to 8 on one build of every image, with settings of the
// caller's that must not reach the programs.
func TestBuildImagesCompilesThePrograms(t *testing.T) {
	t.Parallel()
	b := srNewBuild(t, false)
	// The toolchain line is not the go line.
	b.write("go.mod", "module example.invalid/x\n\ngo 1.23.7\n\ntoolchain go1.99.1\n")
	b.tag("v2027.1.1", b.bad(1000))
	b.tag("v2027.2.1", b.good(2000))
	head := b.good(9000)

	hostile := map[string]string{
		"GOENV": "/hostile/env", "GOFLAGS": "-tags=hostile", "GOWORK": "/hostile/go.work",
		"GOEXPERIMENT": "hostileexperiment", "GOFIPS140": "latest", "GOOS": "windows",
		"GOARCH": "wasm", "GOAMD64": "v3", "GOARM64": "v9.0", "GOTOOLCHAIN": "local",
		"CGO_ENABLED": "1",
	}
	kept := map[string]string{
		"GOCACHE": "/kept/cache", "GOMODCACHE": "/kept/mod", "GOPATH": "/kept/path", "GOPROXY": "https://proxy.invalid",
	}
	for _, m := range []map[string]string{hostile, kept} {
		for name, value := range m {
			b.set = append(b.set, name+"="+value)
		}
	}
	files := b.checkoutFiles()

	res := b.build("--tags-as-held")
	b.wantBake(res, srAt(2000, "v2027.2.1", "removal"), "yes", 9000)
	if res.stdout != head+"\n" {
		t.Errorf("stdout %q, want the tag %s alone", res.stdout, head)
	}

	compiles := b.compiled()
	if len(compiles) == 0 {
		t.Fatal("go build did not run")
	}
	for _, c := range compiles {
		for name, value := range hostile {
			got := c.env[name]
			if strings.Contains(got, value) {
				t.Errorf("go build %q saw the caller's %s: %q", c.packages(), name, got)
			}
		}
		for name, want := range map[string]string{
			"GOENV": "off", "GOOS": "linux", "CGO_ENABLED": "0", "GOTOOLCHAIN": "go1.23.7",
		} {
			if c.env[name] != want {
				t.Errorf("go build %q saw %s=%q, want %q", c.packages(), name, c.env[name], want)
			}
		}
		// Unset or empty leaves go the machine's own.
		if arch := c.env["GOARCH"]; arch != "" && arch != "UNSET" && arch != runtime.GOARCH {
			t.Errorf("go build %q saw GOARCH=%q, want this machine's", c.packages(), arch)
		}
		for name, want := range kept {
			if c.env[name] != want {
				t.Errorf("go build %q saw %s=%q, want the caller's %q", c.packages(), name, c.env[name], want)
			}
		}
	}

	b.wantLinked(head, srAt(2000, "v2027.2.1", "removal"), "yes", 9000)
	backend := filepath.Clean(b.compiledOf(biBackend).after("-o"))
	fake := filepath.Clean(b.compiledOf(biFakeIDP).after("-o"))
	root := b.bakeSaw().binaries
	if backend != filepath.Join(root, "backend") || fake != filepath.Join(root, "fakeidp") {
		t.Errorf("compiled into %s and %s, want backend/ and fakeidp/ of %s", backend, fake, root)
	}
	b.wantBinaries("backend/healthcheck", "backend/migrate", "backend/server", "deployer/deployer", "fakeidp/fakeidp")
	b.wantNoTemporaries()
	if after := b.checkoutFiles(); !slices.Equal(after, files) {
		t.Errorf("the checkout held %q, now %q", files, after)
	}
}

// Criterion 6 and the note on `go env -w`: the places set only in the file
// GOENV names reach go build.
func TestBuildImagesCompilesWithThePlacesGoEnvWrote(t *testing.T) {
	t.Parallel()
	b := srNewBuild(t, false)
	b.good(9000)

	root := filepath.Dir(b.dir)
	places := map[string]string{
		"GOCACHE":    filepath.Join(root, "written-cache"),
		"GOMODCACHE": filepath.Join(root, "written-mod"),
		"GOPATH":     filepath.Join(root, "written-path"),
		"GOPROXY":    "https://proxy.invalid",
	}
	var written strings.Builder
	for name, value := range places {
		written.WriteString(name + "=" + value + "\n")
	}
	file := filepath.Join(root, "go.env")
	writeFile(t, file, written.String())

	// The environment would take precedence over the file.
	b.extra = slices.DeleteFunc(slices.Clone(b.extra), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		_, ok := places[name]
		return ok
	})
	b.set = []string{"GOENV=" + file}

	wantExit(t, b.build(), 0)
	compiles := b.compiled()
	if len(compiles) == 0 {
		t.Fatal("go build did not run")
	}
	for _, c := range compiles {
		for name, want := range places {
			if c.env[name] != want {
				t.Errorf("go build %q saw %s=%q, want %q", c.packages(), name, c.env[name], want)
			}
		}
	}
}

// Criteria 3, 5 and 8 with --public, on uncommitted work: the fake provider is
// not compiled, and the dirty tag is the one linked in.
func TestBuildImagesPublicDoesNotCompileTheFakeProvider(t *testing.T) {
	t.Parallel()
	b := srNewBuild(t, false)
	head := b.good(9000)
	b.write(secondFile, addOnly)
	files := b.checkoutFiles()

	res := b.build("--public", "--allow-dirty")
	wantExit(t, res, 0)
	tag := strings.TrimSuffix(res.stdout, "\n")
	if !strings.HasPrefix(tag, head+"-dirty-") {
		t.Fatalf("stdout %q, want a dirty tag of %s", res.stdout, head)
	}
	if n := len(b.compiled()); n != 2 {
		t.Errorf("%d builds, want the backend's and the deployer's alone: %q", n, srRead(t, b.compiles))
	}
	b.compiledOf(biDeployer)
	if strings.Contains(srRead(t, b.compiles), "fakeidp") {
		t.Errorf("fakeidp was compiled: %q", srRead(t, b.compiles))
	}
	b.wantLinked(tag, srAll, "no", 9000)
	b.wantBinaries("backend/healthcheck", "backend/migrate", "backend/server", "deployer/deployer")
	b.wantNoTemporaries()
	if after := b.checkoutFiles(); !slices.Equal(after, files) {
		t.Errorf("the checkout held %q, now %q", files, after)
	}
}

// Criterion 5: an image already on the machine has nothing compiled for it.
func TestBuildImagesCompilesOnlyForMissingImages(t *testing.T) {
	t.Parallel()
	b := srNewBuild(t, false)
	b.good(9000)
	b.set = []string{"PRESENT=nommie-backend nommie-deployer"}
	wantExit(t, b.build(), 0)
	if n := len(b.compiled()); n != 1 {
		t.Errorf("%d builds, want the fake provider's alone: %q", n, srRead(t, b.compiles))
	}
	b.compiledOf(biFakeIDP)
	b.wantNoTemporaries()
}

// Criteria 4 and 8: a build that fails, at the compiler or at bake, prints no
// tag and leaves nothing behind.
func TestBuildImagesFailedBuildLeavesNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, set string
		baked     bool
	}{
		{"the backend does not compile", "GO_FAIL=./cmd/migrate", false},
		{"the fake provider does not compile", "GO_FAIL=./cmd/fakeidp", false},
		{"bake fails", "BAKE_FAIL=1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := srNewBuild(t, false)
			b.good(9000)
			b.set = []string{tc.set}
			files := b.checkoutFiles()
			res := b.build()
			if res.code == 0 || res.stdout != "" {
				t.Errorf("exit %d, stdout %q; want a failure and nothing", res.code, res.stdout)
			}
			if len(b.compiled()) == 0 {
				t.Fatalf("go build did not run; output %q", output(res))
			}
			if baked := srRead(t, b.bakes) != ""; baked != tc.baked {
				t.Errorf("bake ran: %v, want %v", baked, tc.baked)
			}
			b.wantNoTemporaries()
			if after := b.checkoutFiles(); !slices.Equal(after, files) {
				t.Errorf("the checkout held %q, now %q", files, after)
			}
		})
	}
}
