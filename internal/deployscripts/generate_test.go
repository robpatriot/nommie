package deployscripts_test

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The stand-ins generate one file from each source, holding that source, so
// that the tests know what the sources generate without running the script.
const (
	// A stand-in for `go tool sqlc generate -f <absolute path>`, which reads
	// and writes relative to the configuration file.
	standInSqlc = `#!/bin/sh
set -eu
[ "$1 $2 $3 $4" = "tool sqlc generate -f" ] || exit 64
case $5 in /*) ;; *) exit 64 ;; esac
[ -f "$5" ] || exit 64
cd "$(dirname "$5")"
mkdir -p internal/storage/db
for f in internal/storage/queries/*.sql; do
  [ -f "$f" ] || continue
  name=internal/storage/db/$(basename "$f").go
  { echo "// query"; cat "$f"; } > "$name"
done
{ echo "// models"; cat internal/storage/migrations/*.sql; } > internal/storage/db/models.go
`

	// A stand-in for `buf --version` and `buf generate -o <folder>`.
	standInBuf = `#!/bin/sh
set -eu
if [ "$1" = --version ]; then cat "$REPO/.buf-version"; exit 0; fi
[ "$1 $2" = "generate -o" ] || exit 64
out=$3
for f in $(find proto -name '*.proto'); do
  rel=${f#proto/}
  rel=${rel%.proto}
  mkdir -p "$(dirname "$out/internal/gen/$rel")" "$(dirname "$out/web/src/gen/$rel")"
  { echo "// go"; cat "$f"; } > "$out/internal/gen/$rel.pb.go"
  { echo "// ts"; cat "$f"; } > "$out/web/src/gen/${rel}_pb.ts"
done
if [ "${FAIL:-}" = buf ]; then echo "buf: a failure" >&2; exit 1; fi
`
)

const (
	compatGo = "internal/gen/compatibility/compatibility.go"
	compatTS = "web/src/gen/compatibility.ts"
)

var generatedFolders = []string{"internal/storage/db", "internal/gen", "web/src/gen"}

type genRepo struct {
	*repo
	script string
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	writeFile(t, path, content)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// newGenRepo makes a repository holding the script and the sources, with no
// generated code.
func newGenRepo(t *testing.T) *genRepo {
	t.Helper()
	r := newRepo(t)
	bin := filepath.Join(filepath.Dir(r.dir), "bin")
	g := &genRepo{repo: r}
	writeExecutable(t, filepath.Join(bin, "go"), standInSqlc)
	writeExecutable(t, filepath.Join(bin, "buf"), standInBuf)
	r.extra = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "REPO=" + r.dir}

	g.script = installFromScripts(t, r.dir, "generate")
	installFromScripts(t, r.dir, "require-buf")
	config, err := os.ReadFile(filepath.Join("..", "..", "sqlc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	g.write(t, "sqlc.yaml", string(config))
	g.write(t, "buf.gen.yaml", "version: v2\n")
	g.write(t, ".buf-version", "1.2.3\n")
	writeExecutable(t, filepath.Join(r.dir, "web/node_modules/.bin/protoc-gen-es"), "#!/bin/sh\n")
	g.write(t, firstFile, migration0001)
	g.write(t, queryFile, queriesAll)
	g.write(t, queriesDir+"/matches.sql", "-- matches\n")
	g.write(t, "proto/nommie/v1/a.proto", "// a\n")
	g.write(t, "proto/nommie/v1/b.proto", "// b\n")
	g.write(t, "proto/compatibility", "7\n")
	return g
}

func (g *genRepo) write(t *testing.T, rel, content string) {
	t.Helper()
	writeFile(t, filepath.Join(g.dir, rel), content)
}

func (g *genRepo) remove(t *testing.T, rel string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(g.dir, rel)); err != nil {
		t.Fatal(err)
	}
}

func (g *genRepo) generate(args ...string) result {
	return run(g.dir, g.env(), "", g.script, args...)
}

// generated reads every file in the generated folders.
func (g *genRepo) generated() (map[string]string, error) {
	files := map[string]string{}
	for _, folder := range generatedFolders {
		err := filepath.WalkDir(filepath.Join(g.dir, folder), func(path string, d fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil || d.IsDir() {
				return err
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(g.dir, path)
			files[filepath.ToSlash(rel)] = string(body)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func (g *genRepo) mustGenerated(t *testing.T) map[string]string {
	t.Helper()
	files, err := g.generated()
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// fromSources is what the stand-ins generate from the sources in setup, the
// compatibility files apart.
func fromSources() map[string]string {
	return map[string]string{
		"internal/storage/db/accounts.sql.go": "// query\n" + queriesAll,
		"internal/storage/db/matches.sql.go":  "// query\n-- matches\n",
		"internal/storage/db/models.go":       "// models\n" + migration0001,
		"internal/gen/nommie/v1/a.pb.go":      "// go\n// a\n",
		"internal/gen/nommie/v1/b.pb.go":      "// go\n// b\n",
		"web/src/gen/nommie/v1/a_pb.ts":       "// ts\n// a\n",
		"web/src/gen/nommie/v1/b_pb.ts":       "// ts\n// b\n",
	}
}

// wantGenerated checks that the generated folders hold want and the two
// compatibility files, each with the number, and nothing else.
func (g *genRepo) wantGenerated(t *testing.T, want map[string]string, number string) {
	t.Helper()
	got := g.mustGenerated(t)
	for _, compat := range []string{compatGo, compatTS} {
		if !strings.Contains(got[compat], "= "+number) {
			t.Errorf("%s does not hold the number %s: %q", compat, number, got[compat])
		}
		delete(got, compat)
	}
	if !maps.Equal(got, want) {
		t.Errorf("generated files are\n%q\nwant\n%q", got, want)
	}
}

// generatedRepo is a repository whose generated code is up to date.
func generatedRepo(t *testing.T) *genRepo {
	t.Helper()
	g := newGenRepo(t)
	wantExit(t, g.generate(), 0)
	g.wantGenerated(t, fromSources(), "7")
	if t.Failed() {
		t.FailNow()
	}
	return g
}

var longAgo = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// age gives everything in the working tree one old modification time, so that
// any later write, creation or removal shows.
func (g *genRepo) age() error {
	return filepath.WalkDir(g.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		return os.Chtimes(path, longAgo, longAgo)
	})
}

// tree is every file and folder of the working tree with its mode, content and
// modification time.
func (g *genRepo) tree() (map[string]string, error) {
	entries := map[string]string{}
	err := filepath.WalkDir(g.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var body []byte
		if !d.IsDir() {
			if body, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		rel, err := filepath.Rel(g.dir, path)
		entries[rel] = fmt.Sprintf("%v %v %q", info.Mode(), info.ModTime().UTC(), body)
		return err
	})
	return entries, err
}

func changedPaths(before, after map[string]string) []string {
	var changed []string
	for path, was := range before {
		if after[path] != was {
			changed = append(changed, path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			changed = append(changed, path)
		}
	}
	slices.Sort(changed)
	return changed
}

// untouched runs the script and fails if anything in the working tree was
// written, created or removed.
func (g *genRepo) untouched(t *testing.T, script func() result) result {
	t.Helper()
	if err := g.age(); err != nil {
		t.Fatal(err)
	}
	before, err := g.tree()
	if err != nil {
		t.Fatal(err)
	}
	res := script()
	after, err := g.tree()
	if err != nil {
		t.Fatal(err)
	}
	if changed := changedPaths(before, after); len(changed) > 0 {
		t.Errorf("the run changed %q; output %q", changed, output(res))
	}
	return res
}

func (g *genRepo) wantNoTemporary(t *testing.T) {
	t.Helper()
	left, err := os.ReadDir(g.tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range left {
		t.Errorf("left in TMPDIR: %s", e.Name())
	}
}

// staleRepo has generated code that a successful run would change in every
// way: a file edited, one missing and one left over, and a source changed.
func staleRepo(t *testing.T) *genRepo {
	t.Helper()
	g := generatedRepo(t)
	g.write(t, "internal/storage/db/models.go", "edited\n")
	g.remove(t, "web/src/gen/nommie/v1/a_pb.ts")
	g.write(t, "internal/gen/old/gone.pb.go", "stale\n")
	g.write(t, "proto/nommie/v1/a.proto", "// a changed\n")
	return g
}

// --check names each file that is out of date and leaves the tree alone; a
// plain run repairs them all.
func TestGenerateCheckReportsAndAPlainRunRepairs(t *testing.T) {
	t.Parallel()
	g := staleRepo(t)
	res := g.untouched(t, func() result { return g.generate("--check") })
	wantExit(t, res, 1)
	mustContain(t, res.stderr, "internal/storage/db/models.go", "web/src/gen/nommie/v1/a_pb.ts",
		"internal/gen/old/gone.pb.go", "internal/gen/nommie/v1/a.pb.go")
	g.wantNoTemporary(t)

	wantExit(t, g.generate(), 0)
	want := fromSources()
	want["internal/gen/nommie/v1/a.pb.go"] = "// go\n// a changed\n"
	want["web/src/gen/nommie/v1/a_pb.ts"] = "// ts\n// a changed\n"
	g.wantGenerated(t, want, "7")
	g.wantNoTemporary(t)
	wantExit(t, g.untouched(t, func() result { return g.generate("--check") }), 0)
}

// A generator that fails part of the way through fails the run, and leaves the
// tree as it was and no temporary folder.
func TestGenerateGeneratorFailureLeavesTreeAlone(t *testing.T) {
	t.Parallel()
	g := staleRepo(t)
	res := g.untouched(t, func() result { return run(g.dir, append(g.env(), "FAIL=buf"), "", g.script) })
	if res.code == 0 {
		t.Errorf("exit 0 with buf failing; output %q", output(res))
	}
	g.wantNoTemporary(t)
}
