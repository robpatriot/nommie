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

	"pgregory.net/rapid"
)

// The stand-ins generate one file from each source, holding that source, so
// that the tests know what the sources generate without running the script.
// Each records the generated folders as it starts and as it ends.
const (
	observeTree = `observe() {
  seen=$(mktemp "$OBSERVED/XXXXXX")
  (cd "$REPO" && find internal/storage/db internal/gen web/src/gen -type f 2>/dev/null | sort |
    while IFS= read -r f; do echo "== $f"; cat "$f"; done) > "$seen"
}
`

	// A stand-in for `go tool sqlc generate -f <absolute path>`, which reads
	// and writes relative to the configuration file.
	standInSqlc = `#!/bin/sh
set -eu
` + observeTree + `[ "$1 $2 $3 $4" = "tool sqlc generate -f" ] || exit 64
case $5 in /*) ;; *) exit 64 ;; esac
[ -f "$5" ] || exit 64
observe
cd "$(dirname "$5")"
mkdir -p internal/storage/db
for f in internal/storage/queries/*.sql; do
  [ -f "$f" ] || continue
  name=internal/storage/db/$(basename "$f").go
  { echo "// query"; cat "$f"; } > "$name"
done
{ echo "// models"; cat internal/storage/migrations/*.sql; } > internal/storage/db/models.go
observe
if [ "${FAIL:-}" = sqlc ]; then echo "sqlc: a failure" >&2; exit 1; fi
`

	// A stand-in for `buf --version` and `buf generate -o <folder>`.
	standInBuf = `#!/bin/sh
set -eu
` + observeTree + `if [ "$1" = --version ]; then cat "$REPO/.buf-version"; exit 0; fi
[ "$1 $2" = "generate -o" ] || exit 64
out=$3
echo "$out" >> "$OUTLOG"
observe
for f in $(find proto -name '*.proto'); do
  rel=${f#proto/}
  rel=${rel%.proto}
  mkdir -p "$(dirname "$out/internal/gen/$rel")" "$(dirname "$out/web/src/gen/$rel")"
  { echo "// go"; cat "$f"; } > "$out/internal/gen/$rel.pb.go"
  { echo "// ts"; cat "$f"; } > "$out/web/src/gen/${rel}_pb.ts"
done
observe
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
	script   string
	observed string
	outLog   string
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	writeFile(t, path, content)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// newGenRepo makes a repository holding the script and the sources, with no
// generated code. With realSqlc the project's sqlc runs; buf is always a
// stand-in.
func newGenRepo(t *testing.T, realSqlc bool) *genRepo {
	t.Helper()
	r := newRepo(t)
	root := filepath.Dir(r.dir)
	bin := filepath.Join(root, "bin")
	g := &genRepo{
		repo:     r,
		observed: filepath.Join(root, "observed"),
		outLog:   filepath.Join(root, "out.log"),
	}
	if err := os.MkdirAll(g.observed, 0o755); err != nil {
		t.Fatal(err)
	}
	if realSqlc {
		r.extra = goEnvironment(t, bin)
	} else {
		writeExecutable(t, filepath.Join(bin, "go"), standInSqlc)
		r.extra = []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
	}
	writeExecutable(t, filepath.Join(bin, "buf"), standInBuf)
	r.extra = append(r.extra, "REPO="+r.dir, "OBSERVED="+g.observed, "OUTLOG="+g.outLog)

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

func (g *genRepo) failing(generator string, args ...string) result {
	return run(g.dir, append(g.env(), "FAIL="+generator), "", g.script, args...)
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
	g := newGenRepo(t, false)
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

// --check passes on what the sources generate, committed or not.
func TestGenerateCheckPassesOnCurrentCodeWhateverIsCommitted(t *testing.T) {
	t.Parallel()
	commit := func(g *genRepo) {
		g.git(g.dir, "add", "-A")
		g.git(g.dir, "commit", "--quiet", "-m", "state")
	}
	t.Run("nothing committed", func(t *testing.T) {
		g := generatedRepo(t)
		wantExit(t, g.untouched(t, func() result { return g.generate("--check") }), 0)
	})
	t.Run("committed", func(t *testing.T) {
		g := generatedRepo(t)
		commit(g)
		wantExit(t, g.untouched(t, func() result { return g.generate("--check") }), 0)
	})
	t.Run("regenerated over an older commit", func(t *testing.T) {
		g := generatedRepo(t)
		commit(g)
		g.write(t, "proto/nommie/v1/a.proto", "// a changed\n")
		g.write(t, "proto/nommie/v1/c.proto", "// c\n")
		g.remove(t, "proto/nommie/v1/b.proto")
		g.write(t, "proto/compatibility", "8\n")
		wantExit(t, g.generate(), 0)
		wantExit(t, g.untouched(t, func() result { return g.generate("--check") }), 0)
	})
}

// Each way the generated code can be out of date: --check names the file and
// leaves the tree alone, and a plain run repairs it, writing nothing else.
func TestGenerateOutOfDateCases(t *testing.T) {
	t.Parallel()
	queries := []string{"internal/storage/db/accounts.sql.go", "internal/storage/db/matches.sql.go", "internal/storage/db/models.go"}
	goProto := []string{"internal/gen/nommie/v1/a.pb.go", "internal/gen/nommie/v1/b.pb.go", compatGo}
	tsProto := []string{"web/src/gen/nommie/v1/a_pb.ts", "web/src/gen/nommie/v1/b_pb.ts", compatTS}

	type outOfDate struct {
		name  string
		spoil func(t *testing.T, g *genRepo)
		named []string
		// change turns what the sources of setup generate into what the
		// spoiled repository's sources generate.
		change func(want map[string]string)
		number string
	}
	edit := func(rel string) outOfDate {
		return outOfDate{
			name:  "edited " + rel,
			spoil: func(t *testing.T, g *genRepo) { g.write(t, rel, "edited by hand\n") },
			named: []string{rel},
		}
	}
	missing := func(rel string, named ...string) outOfDate {
		return outOfDate{
			name:  "missing " + rel,
			spoil: func(t *testing.T, g *genRepo) { g.remove(t, rel) },
			named: named,
		}
	}
	leftover := func(rel string) outOfDate {
		return outOfDate{
			name:  "leftover " + rel,
			spoil: func(t *testing.T, g *genRepo) { g.write(t, rel, "stale\n") },
			named: []string{rel},
		}
	}
	cases := []outOfDate{
		edit("internal/storage/db/models.go"),
		edit("internal/gen/nommie/v1/a.pb.go"),
		edit("web/src/gen/nommie/v1/b_pb.ts"),
		edit(compatGo),
		edit(compatTS),
		missing("internal/storage/db/models.go", "internal/storage/db/models.go"),
		missing(compatGo, compatGo),
		missing(compatTS, compatTS),
		missing("internal/storage/db", queries...),
		missing("internal/gen", goProto...),
		missing("web/src/gen", tsProto...),
		leftover("internal/storage/db/gone.sql.go"),
		leftover("internal/gen/old/v1/gone.pb.go"),
		leftover("web/src/gen/old/v1/gone_pb.ts"),
		{
			name:   "query source removed",
			spoil:  func(t *testing.T, g *genRepo) { g.remove(t, queriesDir+"/matches.sql") },
			named:  []string{"internal/storage/db/matches.sql.go"},
			change: func(want map[string]string) { delete(want, "internal/storage/db/matches.sql.go") },
		},
		{
			name:  "proto source removed",
			spoil: func(t *testing.T, g *genRepo) { g.remove(t, "proto/nommie/v1/b.proto") },
			named: []string{"internal/gen/nommie/v1/b.pb.go", "web/src/gen/nommie/v1/b_pb.ts"},
			change: func(want map[string]string) {
				delete(want, "internal/gen/nommie/v1/b.pb.go")
				delete(want, "web/src/gen/nommie/v1/b_pb.ts")
			},
		},
		{
			name:  "proto source added",
			spoil: func(t *testing.T, g *genRepo) { g.write(t, "proto/nommie/v2/c.proto", "// c\n") },
			named: []string{"internal/gen/nommie/v2/c.pb.go", "web/src/gen/nommie/v2/c_pb.ts"},
			change: func(want map[string]string) {
				want["internal/gen/nommie/v2/c.pb.go"] = "// go\n// c\n"
				want["web/src/gen/nommie/v2/c_pb.ts"] = "// ts\n// c\n"
			},
		},
		{
			name:   "number changed",
			spoil:  func(t *testing.T, g *genRepo) { g.write(t, "proto/compatibility", "123456\n") },
			named:  []string{compatGo, compatTS},
			number: "123456",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := generatedRepo(t)
			tc.spoil(t, g)

			before := g.mustGenerated(t)
			g.forgetObservations(t)
			res := g.untouched(t, func() result { return g.generate("--check") })
			wantExit(t, res, 1)
			mustContain(t, res.stderr, tc.named...)
			g.wantObserved(t, before)
			g.wantNoTemporary(t)

			want, number := fromSources(), "7"
			if tc.change != nil {
				tc.change(want)
			}
			if tc.number != "" {
				number = tc.number
			}
			if err := g.age(); err != nil {
				t.Fatal(err)
			}
			wantExit(t, g.generate(), 0)
			g.wantGenerated(t, want, number)
			g.wantNoTemporary(t)
			// What was already correct was not written to.
			after := g.mustGenerated(t)
			for path, content := range before {
				if now, ok := after[path]; !ok || now != content {
					continue
				}
				info, err := os.Stat(filepath.Join(g.dir, path))
				if err != nil {
					t.Fatal(err)
				}
				if !info.ModTime().Equal(longAgo) {
					t.Errorf("%s was already correct and was written to", path)
				}
			}
			wantExit(t, g.untouched(t, func() result { return g.generate("--check") }), 0)
		})
	}
}

func (g *genRepo) forgetObservations(t *testing.T) {
	t.Helper()
	g.observations(t, func(path string) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	})
}

func (g *genRepo) observations(t *testing.T, each func(path string)) int {
	t.Helper()
	entries, err := os.ReadDir(g.observed)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		each(filepath.Join(g.observed, e.Name()))
	}
	return len(entries)
}

// wantObserved checks that each time a generator looked at the tree, the
// generated folders held files.
func (g *genRepo) wantObserved(t *testing.T, files map[string]string) {
	t.Helper()
	var want strings.Builder
	for _, path := range slices.Sorted(maps.Keys(files)) {
		want.WriteString("== " + path + "\n" + files[path])
	}
	n := g.observations(t, func(path string) {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want.String() {
			t.Errorf("while a generator ran the generated files were\n%q\nwant\n%q", got, want.String())
		}
	})
	if n == 0 {
		t.Error("no generator observed the tree")
	}
}

// A passing check too leaves every file in place while it generates.
func TestGenerateCheckKeepsFilesInPlaceWhenItPasses(t *testing.T) {
	t.Parallel()
	g := generatedRepo(t)
	files := g.mustGenerated(t)
	g.forgetObservations(t)
	wantExit(t, g.untouched(t, func() result { return g.generate("--check") }), 0)
	g.wantObserved(t, files)
}

// A run over correct code writes nothing in the generated folders.
func TestGenerateWritesNothingWhenCurrent(t *testing.T) {
	t.Parallel()
	g := generatedRepo(t)
	wantExit(t, g.untouched(t, func() result { return g.generate() }), 0)
	g.wantNoTemporary(t)
}

// The temporary folder is made under TMPDIR, and removed.
func TestGenerateTemporaryFolderFollowsTMPDIR(t *testing.T) {
	t.Parallel()
	g := generatedRepo(t)
	wantExit(t, g.generate("--check"), 0)
	log, err := os.ReadFile(g.outLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range strings.Fields(string(log)) {
		if !strings.HasPrefix(out, g.tmp+string(filepath.Separator)) {
			t.Errorf("buf was given %s; want a folder under TMPDIR %s", out, g.tmp)
		}
	}
	g.wantNoTemporary(t)
}

// Any mixture of edited, missing and leftover files is reported by --check
// and repaired by a plain run.
func TestGenerateRepairsAnyDamage(t *testing.T) {
	t.Parallel()
	g := generatedRepo(t)
	correct := g.mustGenerated(t)
	paths := slices.Sorted(maps.Keys(correct))

	rapid.Check(t, func(rt *rapid.T) {
		check := func(err error) {
			if err != nil {
				rt.Fatal(err)
			}
		}
		put := func(rel, content string) {
			path := filepath.Join(g.dir, rel)
			check(os.MkdirAll(filepath.Dir(path), 0o755))
			check(os.WriteFile(path, []byte(content), 0o644))
		}
		for _, folder := range generatedFolders {
			check(os.RemoveAll(filepath.Join(g.dir, folder)))
		}
		for path, content := range correct {
			put(path, content)
		}

		damaged := map[string]bool{}
		for _, path := range paths {
			switch rapid.SampledFrom([]string{"keep", "keep", "edit", "append", "delete"}).Draw(rt, path) {
			case "edit":
				put(path, "edited\n")
				damaged[path] = true
			case "append":
				put(path, correct[path]+"\n")
				damaged[path] = true
			case "delete":
				check(os.Remove(filepath.Join(g.dir, path)))
				damaged[path] = true
			}
		}
		for _, folder := range generatedFolders {
			if rapid.IntRange(0, 5).Draw(rt, "drop "+folder) == 0 {
				check(os.RemoveAll(filepath.Join(g.dir, folder)))
				for _, path := range paths {
					if strings.HasPrefix(path, folder+"/") {
						damaged[path] = true
					}
				}
			}
		}
		extra := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) string {
			return rapid.SampledFrom(generatedFolders).Draw(rt, "folder") +
				rapid.SampledFrom([]string{"/", "/old/", "/nommie/v1/"}).Draw(rt, "sub") +
				"left_" + rapid.StringMatching(`[a-z]{1,6}`).Draw(rt, "name")
		}), 0, 3).Draw(rt, "leftovers")
		for _, path := range extra {
			put(path, "stale\n")
			damaged[path] = true
		}

		check(g.age())
		before, err := g.tree()
		check(err)
		res := g.generate("--check")
		want := 0
		if len(damaged) > 0 {
			want = 1
		}
		if res.code != want {
			rt.Fatalf("--check: exit %d, want %d; output %q", res.code, want, output(res))
		}
		for path := range damaged {
			if !strings.Contains(res.stderr, path) {
				rt.Fatalf("--check does not name %s: %q", path, res.stderr)
			}
		}
		after, err := g.tree()
		check(err)
		if changed := changedPaths(before, after); len(changed) > 0 {
			rt.Fatalf("--check changed %q", changed)
		}

		if res := g.generate(); res.code != 0 {
			rt.Fatalf("generate: exit %d; output %q", res.code, output(res))
		}
		got, err := g.generated()
		check(err)
		if !maps.Equal(got, correct) {
			rt.Fatalf("after generate the files are\n%q\nwant\n%q", got, correct)
		}
		for _, path := range paths {
			if damaged[path] {
				continue
			}
			info, err := os.Stat(filepath.Join(g.dir, path))
			check(err)
			if !info.ModTime().Equal(longAgo) {
				rt.Fatalf("%s was already correct and was written to", path)
			}
		}
		if res := g.generate("--check"); res.code != 0 {
			rt.Fatalf("--check after generate: exit %d; output %q", res.code, output(res))
		}
	})
	g.wantNoTemporary(t)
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

// A generator that fails part of the way through fails the run, in either
// form, and leaves the tree as it was and no temporary folder.
func TestGenerateGeneratorFailureLeavesTreeAlone(t *testing.T) {
	t.Parallel()
	for _, generator := range []string{"sqlc", "buf"} {
		for name, args := range map[string][]string{"generate": nil, "check": {"--check"}} {
			t.Run(generator+" "+name, func(t *testing.T) {
				g := staleRepo(t)
				files := g.mustGenerated(t)
				g.forgetObservations(t)
				res := g.untouched(t, func() result { return g.failing(generator, args...) })
				if res.code == 0 {
					t.Errorf("exit 0 with %s failing; output %q", generator, output(res))
				}
				g.wantObserved(t, files)
				g.wantNoTemporary(t)
			})
		}
	}
}

// A compatibility file that holds no number fails the run, in either form,
// and leaves the tree as it was and no temporary folder.
func TestGenerateInvalidNumberLeavesTreeAlone(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"empty": "", "blank line": "\n", "word": "seven\n", "trailing letter": "7a\n",
		"negative": "-7\n", "fraction": "7.5\n", "two on a line": "7 8\n", "two lines": "7\n8\n",
	} {
		for form, args := range map[string][]string{"generate": nil, "check": {"--check"}} {
			t.Run(name+" "+form, func(t *testing.T) {
				g := staleRepo(t)
				g.write(t, "proto/compatibility", content)
				res := g.untouched(t, func() result { return g.generate(args...) })
				if res.code == 0 {
					t.Errorf("number %q: exit 0; output %q", content, output(res))
				}
				g.wantNoTemporary(t)
			})
		}
	}
}

// An argument other than --check is a usage error and changes nothing.
func TestGenerateRejectsOtherArguments(t *testing.T) {
	t.Parallel()
	for _, arg := range []string{"--chekc", "check", "-c", "--check=true", "--help", "internal/gen"} {
		t.Run(arg, func(t *testing.T) {
			g := staleRepo(t)
			wantExit(t, g.untouched(t, func() result { return g.generate(arg) }), 2)
			g.wantNoTemporary(t)
		})
	}
}

// The project's own sqlc must find the migrations and queries from a
// configuration outside the tree.
func TestGenerateWithRealSqlc(t *testing.T) {
	t.Parallel()
	g := newGenRepo(t, true)
	g.remove(t, queriesDir+"/matches.sql")
	wantExit(t, g.generate(), 0)
	files := g.mustGenerated(t)
	for path, holds := range map[string]string{
		"internal/storage/db/models.go":       "EmailAddress",
		"internal/storage/db/accounts.sql.go": "GetEmail",
	} {
		if !strings.Contains(files[path], holds) {
			t.Fatalf("%s does not hold %s: %q", path, holds, files[path])
		}
	}
	wantExit(t, g.untouched(t, func() result { return g.generate("--check") }), 0)

	g.write(t, queryFile, queriesWithGhost)
	for _, args := range [][]string{nil, {"--check"}} {
		res := g.untouched(t, func() result { return g.generate(args...) })
		if res.code == 0 {
			t.Errorf("%q with a query sqlc refuses: exit 0; output %q", args, output(res))
		}
		g.wantNoTemporary(t)
	}

	g.remove(t, queryFile)
	g.write(t, queriesDir+"/matches.sql", "-- name: ListMatches :many\nSELECT id, user_id FROM matches;\n")
	res := g.untouched(t, func() result { return g.generate("--check") })
	wantExit(t, res, 1)
	mustContain(t, res.stderr, "internal/storage/db/accounts.sql.go", "internal/storage/db/matches.sql.go")
	wantExit(t, g.generate(), 0)
	if _, ok := g.mustGenerated(t)["internal/storage/db/accounts.sql.go"]; ok {
		t.Error("the output of a removed query file is still there")
	}
	wantExit(t, g.generate("--check"), 0)
}
