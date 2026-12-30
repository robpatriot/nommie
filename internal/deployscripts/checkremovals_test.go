package deployscripts_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	migrationsDir = "internal/storage/migrations"
	queriesDir    = "internal/storage/queries"
	firstFile     = migrationsDir + "/0001_initial.sql"
	secondFile    = migrationsDir + "/0002_change.sql"
	queryFile     = queriesDir + "/accounts.sql"
)

const migration0001 = `-- +goose Up

CREATE TABLE users (
    id            bigint PRIMARY KEY,
    email_address text   NOT NULL,
    handle        text   NOT NULL
);

CREATE TABLE matches (
    id      bigint PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE
);

-- +goose Down

DROP TABLE matches;
DROP TABLE users;
`

const queriesAll = `-- name: GetEmail :one
SELECT id, email_address FROM users WHERE id = $1;

-- name: GetHandle :one
SELECT handle FROM users WHERE id = $1;

-- name: ListMatches :many
SELECT id, user_id FROM matches;
`

const queriesWithoutEmail = `-- name: GetHandle :one
SELECT handle FROM users WHERE id = $1;

-- name: ListMatches :many
SELECT id, user_id FROM matches;
`

const queriesWithGhost = `-- name: GetGhost :one
SELECT ghost_column FROM users WHERE id = $1;
`

const (
	dropColumn = `-- +goose Up
ALTER TABLE users DROP COLUMN email_address;

-- +goose Down
ALTER TABLE users ADD COLUMN email_address text NOT NULL DEFAULT '';
`
	dropTable = `-- +goose Up
DROP TABLE matches;

-- +goose Down
CREATE TABLE matches (id bigint PRIMARY KEY, user_id bigint NOT NULL);
`
	renameColumn = `-- +goose Up
ALTER TABLE users RENAME COLUMN handle TO nickname;

-- +goose Down
ALTER TABLE users RENAME COLUMN nickname TO handle;
`
	addOnly = `-- +goose Up
CREATE TABLE badges (id bigint PRIMARY KEY, label text);
ALTER TABLE users ADD COLUMN bio text;

-- +goose Down
ALTER TABLE users DROP COLUMN bio;
DROP TABLE badges;
`
)

// removals is a repository holding the removal check, with the deployer's
// program and the real sqlc reachable through a stand-in go.
type removals struct {
	*repo
	script string
	t      *testing.T
}

// projectRoot is the root of the checkout the tests run in.
func projectRoot() (string, error) { return filepath.Abs(filepath.Join("..", "..")) }

// builtSqlc is the path of the project's sqlc, which `go tool -n` builds if
// need be. It is asked for once for the whole package.
var builtSqlc = sync.OnceValues(func() (string, error) {
	root, err := projectRoot()
	if err != nil {
		return "", err
	}
	res := run(root, os.Environ(), "", "go", "tool", "-n", "sqlc")
	if res.code != 0 {
		return "", fmt.Errorf("go tool -n sqlc: exit %d: %s", res.code, res.stderr)
	}
	return strings.TrimSpace(res.stdout), nil
})

// goEnvironment gives the scripts the real go's caches and settings, since
// HOME is a temporary folder, and a go that runs the real one in the
// project's root, where go.mod is. That go runs `go tool sqlc` as the built
// sqlc itself: the go command takes many times as long to find a tool as
// sqlc takes to run, and one test may ask for it ten times. `go tool deployer`
// is the test binary, for the reason TestMain gives.
func goEnvironment(t *testing.T, bin string) []string {
	t.Helper()
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root, err := projectRoot()
	if err != nil {
		t.Fatal(err)
	}
	sqlc, err := builtSqlc()
	if err != nil {
		t.Fatal(err)
	}
	res := run(root, os.Environ(), "", realGo, "env", "GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS", "GOTOOLCHAIN", "GOPROXY")
	if res.code != 0 {
		t.Fatalf("go env: %s", res.stderr)
	}
	lines := strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("go env printed %q", res.stdout)
	}
	writeFile(t, filepath.Join(bin, "go"), "#!/bin/bash\n"+goToolDeployer(t)+`
if [ "$1 $2" = "tool sqlc" ]; then
  shift 2
  cd "$PROJECT_ROOT" && exec "$BUILT_SQLC" "$@"
fi
exec "$REAL_GO" -C "$PROJECT_ROOT" "$@"
`)
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"REAL_GO=" + realGo,
		"BUILT_SQLC=" + sqlc,
		"PROJECT_ROOT=" + root,
		"GOCACHE=" + lines[0],
		"GOMODCACHE=" + lines[1],
		"GOPATH=" + lines[2],
		"GOTOOLCHAIN=" + lines[4],
		"GOPROXY=" + lines[5],
	}
	if lines[3] != "" {
		env = append(env, "GOFLAGS="+lines[3])
	}
	return env
}

// newRemovals makes a repository whose one commit holds the scripts alone.
func newRemovals(t *testing.T) *removals {
	t.Helper()
	r := newRepo(t)
	r.extra = goEnvironment(t, filepath.Join(filepath.Dir(r.dir), "bin"))
	x := &removals{repo: r, t: t}
	x.script = installFromScripts(t, r.dir, "check-removals")
	x.commitAll("scripts")
	return x
}

func (x *removals) commitAll(msg string) string {
	x.t.Helper()
	x.git(x.dir, "add", "-A")
	x.git(x.dir, "commit", "--quiet", "--allow-empty", "-m", msg)
	return x.git(x.dir, "rev-parse", "HEAD")
}

func (x *removals) write(rel, content string) {
	x.t.Helper()
	writeFile(x.t, filepath.Join(x.dir, rel), content)
}

// seed writes the first migration and the queries, and commits them.
func (x *removals) seed(queries string) string {
	x.t.Helper()
	x.write(firstFile, migration0001)
	x.write(queryFile, queries)
	return x.commitAll("seed")
}

func (x *removals) check(args ...string) result {
	return run(x.dir, x.env(), "", x.script, args...)
}

func output(res result) string { return res.stdout + "\n" + res.stderr }

func wantExit(t *testing.T, res result, want int) {
	t.Helper()
	if res.code != want {
		t.Fatalf("exit %d, want %d; output %q", res.code, want, output(res))
	}
}

func mustContain(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output %q does not contain %q", out, w)
		}
	}
}

// Criterion 1: queries that compile against the schema pass.
func TestCheckRemovalsPassesWhenQueriesCompile(t *testing.T) {
	t.Parallel()
	x := newRemovals(t)
	c := x.seed(queriesAll)
	x.tag("v2027.1.1", c)
	wantExit(t, x.check(), 0)
}

// Criteria 2 to 4: a second migration that drops a column, drops a table or
// renames a column fails, naming the query file and what was removed.
func TestCheckRemovalsFailsOnRemoval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, migration, named string
	}{
		{"dropped column", dropColumn, "email_address"},
		{"dropped table", dropTable, "matches"},
		{"renamed column", renameColumn, "handle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newRemovals(t)
			c := x.seed(queriesAll)
			x.tag("v2027.1.1", c)
			x.write(secondFile, tc.migration)
			res := x.check()
			wantExit(t, res, 1)
			mustContain(t, output(res), "accounts.sql", tc.named)
		})
	}
}

// Criterion 5: a second migration that only adds passes.
func TestCheckRemovalsPassesOnAdditions(t *testing.T) {
	t.Parallel()
	x := newRemovals(t)
	c := x.seed(queriesAll)
	x.tag("v2027.1.1", c)
	x.write(secondFile, addOnly)
	wantExit(t, x.check(), 0)
}

// Criterion 6: the queries compiled are the base's, not the working tree's.
func TestCheckRemovalsUsesTheBasesQueries(t *testing.T) {
	t.Parallel()
	x := newRemovals(t)
	withEmail := x.seed(queriesAll)
	x.write(queryFile, queriesWithoutEmail)
	without := x.commitAll("queries stop naming the column")
	x.write(secondFile, dropColumn)

	res := x.check(withEmail)
	wantExit(t, res, 1)
	mustContain(t, output(res), "email_address")
	wantExit(t, x.check(without), 0)
}

// Criterion 7: with no argument the base is the highest full version.
func TestCheckRemovalsDefaultBaseIsHighestFullVersion(t *testing.T) {
	t.Parallel()
	x := newRemovals(t)
	a := x.seed(queriesAll)
	x.tag("v2027.3.9", a)
	x.write(queryFile, queriesWithoutEmail)
	b := x.commitAll("v2027.3.10 stops using the column")
	x.tag("v2027.3.10", b)
	x.write(queryFile, queriesAll)
	c := x.commitAll("a candidate uses it again")
	x.tag("v2027.4.1-rc.1", c)
	x.write(secondFile, dropColumn)

	res := x.check()
	wantExit(t, res, 0)
	mustContain(t, output(res), "v2027.3.10")
}

// Criterion 8: with no full version among the tags the check passes and says
// there is nothing to compare with.
func TestCheckRemovalsWithoutFullVersionPasses(t *testing.T) {
	t.Parallel()
	for name, tags := range map[string][]string{
		"no tags":        nil,
		"candidate only": {"v2027.3.2-rc.1"},
		"other tags":     {"latest"},
	} {
		t.Run(name, func(t *testing.T) {
			x := newRemovals(t)
			c := x.seed(queriesAll)
			for _, tag := range tags {
				x.tag(tag, c)
			}
			x.write(secondFile, dropColumn)
			res := x.check()
			wantExit(t, res, 0)
			mustContain(t, strings.ToLower(output(res)), "compare")
		})
	}
}

// Criterion 9: an argument is the base, a commit or a tag; one that is not a
// commit says to fetch; two arguments are a usage error.
func TestCheckRemovalsArgument(t *testing.T) {
	t.Parallel()
	x := newRemovals(t)
	c := x.seed(queriesAll)
	x.tag("v2027.1.1", c)
	x.write(queryFile, queriesWithoutEmail)
	x.commitAll("head moves on")
	x.write(secondFile, dropColumn)

	t.Run("commit", func(t *testing.T) { wantExit(t, x.check(c), 1) })
	t.Run("tag", func(t *testing.T) { wantExit(t, x.check("v2027.1.1"), 1) })
	t.Run("head", func(t *testing.T) { wantExit(t, x.check("HEAD"), 0) })
	for _, base := range []string{"v2030.1.1", strings.Repeat("ab", 20), "no-such-ref"} {
		t.Run("missing "+base, func(t *testing.T) {
			res := x.check(base)
			wantExit(t, res, 1)
			mustContain(t, strings.ToLower(output(res)), "fetch")
		})
	}
	t.Run("two arguments", func(t *testing.T) { wantExit(t, x.check(c, "HEAD"), 2) })
	t.Run("three arguments", func(t *testing.T) { wantExit(t, x.check(c, "HEAD", "HEAD"), 2) })
}

// Criterion 10: an edited first migration, or a base without one, skips the
// check without compiling.
func TestCheckRemovalsSkipsWhenFirstMigrationEdited(t *testing.T) {
	t.Parallel()
	t.Run("edited", func(t *testing.T) {
		x := newRemovals(t)
		c := x.seed(queriesWithGhost) // would not compile
		x.tag("v2027.1.1", c)
		x.write(firstFile, migration0001+"\n-- an edit\nCREATE TABLE extra (id bigint);\n")
		for _, args := range [][]string{nil, {"v2027.1.1"}, {c}} {
			res := x.check(args...)
			wantExit(t, res, 0)
			mustContain(t, strings.ToLower(output(res)), "first migration")
		}
	})
	t.Run("base has none", func(t *testing.T) {
		x := newRemovals(t)
		base := x.git(x.dir, "rev-parse", "HEAD")
		x.tag("v2027.1.1", base)
		x.write(firstFile, migration0001)
		x.write(queryFile, queriesAll)
		for _, args := range [][]string{nil, {base}} {
			res := x.check(args...)
			wantExit(t, res, 0)
			mustContain(t, strings.ToLower(output(res)), "first migration")
		}
	})
}

// Criterion 11: the word CASCADE is refused line by line, apart from the two
// foreign-key forms on one line and text after --.
func TestCheckRemovalsCascade(t *testing.T) {
	t.Parallel()
	const up = "-- +goose Up\n"
	refused := []struct {
		name, body string
		line       int
		oneLine    bool
	}{
		{"drop table", up + "DROP TABLE matches CASCADE;\n", 2, false},
		{"lower case", up + "drop table matches cascade;\n", 2, false},
		{"mixed case", up + "DROP TYPE theme Cascade;\n", 2, false},
		{"drop column", up + "ALTER TABLE users DROP COLUMN handle CASCADE;\n", 2, false},
		{"truncate", up + "TRUNCATE matches CASCADE;\n", 2, false},
		{"down section", up + "SELECT 1;\n\n-- +goose Down\nDROP TABLE matches CASCADE;\n", 5, false},
		{"on delete split", up + "SELECT 1;\nALTER TABLE matches ADD FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE\n    CASCADE;\n", 4, true},
		{"on update split", up + "ALTER TABLE matches ADD FOREIGN KEY (user_id) REFERENCES users (id) ON UPDATE\nCASCADE;\n", 3, true},
		{"after a comment line", up + "-- note\nDROP TABLE matches CASCADE;\n", 3, false},
	}
	allowed := map[string]string{
		"on delete":          up + "ALTER TABLE matches ADD FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;\n",
		"on update":          up + "ALTER TABLE matches ADD FOREIGN KEY (user_id) REFERENCES users (id) ON UPDATE CASCADE;\n",
		"spacing":            up + "ALTER TABLE matches ADD FOREIGN KEY (user_id) REFERENCES users (id) on   delete \t cascade;\n",
		"both":               up + "ALTER TABLE matches ADD FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE ON UPDATE CASCADE;\n",
		"comment line":       up + "-- DROP TABLE matches CASCADE;\nSELECT 1;\n",
		"trailing comment":   up + "SELECT 1; -- CASCADE\n",
		"comment after stmt": up + "DROP TABLE matches; -- not CASCADE\n",
	}

	x := newRemovals(t)
	x.seed(queriesAll)
	// No tag: were the refusal not first, the check would pass for want of a
	// version to compare with.
	for _, tc := range refused {
		t.Run("refused "+tc.name, func(t *testing.T) {
			x.write(secondFile, tc.body)
			res := x.check()
			wantExit(t, res, 1)
			out := output(res)
			named := false
			for _, l := range strings.Split(out, "\n") {
				if strings.Contains(l, "0002_change.sql") && strings.Contains(l, strconv.Itoa(tc.line)) {
					named = true
				}
			}
			if !named {
				t.Errorf("no line of %q names 0002_change.sql and line %d", out, tc.line)
			}
			if tc.oneLine {
				mustContain(t, strings.ToLower(out), "one line")
			}
		})
	}
	for name, body := range allowed {
		t.Run("allowed "+name, func(t *testing.T) {
			x.write(secondFile, body)
			wantExit(t, x.check(), 0)
		})
	}
}

// Criterion 11: the refusal comes before the skip and the compile, whether or
// not the first migration was edited.
func TestCheckRemovalsCascadeComesFirst(t *testing.T) {
	t.Parallel()
	t.Run("first migration unedited", func(t *testing.T) {
		x := newRemovals(t)
		c := x.seed(queriesAll)
		x.tag("v2027.1.1", c)
		x.write(secondFile, "-- +goose Up\nDROP TABLE nothing CASCADE;\n")
		res := x.check()
		wantExit(t, res, 1)
		mustContain(t, output(res), "0002_change.sql")
	})
	t.Run("first migration edited", func(t *testing.T) {
		x := newRemovals(t)
		c := x.seed(queriesAll)
		x.tag("v2027.1.1", c)
		x.write(firstFile, strings.Replace(migration0001, "DROP TABLE matches;", "DROP TABLE matches CASCADE;", 1))
		res := x.check()
		wantExit(t, res, 1)
		mustContain(t, output(res), "0001_initial.sql")
	})
}

// Criterion 12: the script changes nothing in the repository, fetches
// nothing, and behaves the same with no remote reachable.
func TestCheckRemovalsWritesNothing(t *testing.T) {
	t.Parallel()
	x := newRemovals(t)
	c := x.seed(queriesAll)
	x.tag("v2027.1.1", c)
	x.git(x.dir, "remote", "set-url", "origin", filepath.Join(filepath.Dir(x.dir), "missing.git"))

	state := func() string {
		return x.git(x.dir, "status", "--porcelain") + "\n--\n" + x.git(x.dir, "tag", "--list") +
			"\n--\n" + x.git(x.dir, "for-each-ref")
	}
	removeSecond := func() {
		if err := os.Remove(filepath.Join(x.dir, secondFile)); err != nil {
			t.Fatal(err)
		}
	}
	scenarios := []struct {
		name      string
		prepare   func()
		args      []string
		wantExit  int
		afterwork func()
	}{
		{"passes", func() {}, nil, 0, nil},
		{"fails", func() { x.write(secondFile, dropColumn) }, nil, 1, removeSecond},
		{"refuses", func() { x.write(secondFile, "-- +goose Up\nTRUNCATE users CASCADE;\n") }, nil, 1, removeSecond},
		{"unknown base", func() {}, []string{"v2099.1.1"}, 1, nil},
		{"skips", func() { x.write(firstFile, migration0001+"\n-- edit\n") }, nil, 0, func() { x.write(firstFile, migration0001) }},
	}
	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			s.prepare()
			before := state()
			wantExit(t, x.check(s.args...), s.wantExit)
			if after := state(); after != before {
				t.Errorf("the repository changed:\nbefore %q\nafter  %q", before, after)
			}
			if s.afterwork != nil {
				s.afterwork()
			}
		})
	}
}

// Criterion 12: a tag that exists only on origin is not fetched.
func TestCheckRemovalsDoesNotFetchTags(t *testing.T) {
	t.Parallel()
	x := newRemovals(t)
	c := x.seed(queriesAll)
	x.pushMain()
	x.tag("v2027.1.1", c)
	x.pushTag("v2027.1.1")
	x.git(x.dir, "tag", "-d", "v2027.1.1")
	wantExit(t, x.check(), 0)
	if tags := x.git(x.dir, "tag", "--list"); tags != "" {
		t.Errorf("tags after the run: %q; want none", tags)
	}
}

// Criterion 13: scripts/lint runs the check with REMOVALS_BASE as its base.
func TestLintRunsCheckRemovals(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "scripts", "lint"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range strings.Split(string(body), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "scripts/check-removals") && strings.Contains(l, "REMOVALS_BASE") {
			found = true
		}
	}
	if !found {
		t.Error("scripts/lint has no line that runs scripts/check-removals with REMOVALS_BASE")
	}
}

// fetchRepos is a repository with tags on origin, and clones of it.
type fetchRepos struct {
	*repo
	commits   []string
	annotated bool
}

func newTagged(t *testing.T, tags ...string) *fetchRepos {
	t.Helper()
	return newTaggedAs(t, false, tags...)
}

// newTaggedAs makes origin hold one commit for each tag, tagged in order, and
// one more on top, which carries no tag.
func newTaggedAs(t *testing.T, annotated bool, tags ...string) *fetchRepos {
	t.Helper()
	r := newRepo(t)
	bin := t.TempDir()
	installGo(t, bin)
	r.extra = []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
	f := &fetchRepos{repo: r, annotated: annotated}
	for range tags {
		f.commits = append(f.commits, r.commit())
	}
	f.commits = append(f.commits, r.commit())
	r.pushMain()
	for i, tag := range tags {
		f.publish(tag, f.commits[i])
	}
	return f
}

// publish tags a commit and pushes the tag to origin.
func (f *fetchRepos) publish(name, commit string) {
	f.tb.Helper()
	if f.annotated {
		f.git(f.dir, "tag", "-a", "-m", "release", name, commit)
	} else {
		f.tag(name, commit)
	}
	f.pushTag(name)
}

func (f *fetchRepos) clone(t *testing.T, shallow bool) (script, dir string) {
	t.Helper()
	if shallow {
		return f.cloneDepth(t, 1)
	}
	return f.cloneDepth(t, 0)
}

// cloneDepth makes a clone of origin without its tags, with the scripts
// installed, and returns the script's path and the clone's folder. A depth of
// 0 is a full clone.
func (f *fetchRepos) cloneDepth(t *testing.T, depth int) (script, dir string) {
	t.Helper()
	root := filepath.Dir(f.dir)
	dir = filepath.Join(root, fmt.Sprintf("clone%d", f.counter))
	f.counter++
	args := []string{"clone", "--quiet", "--no-tags"}
	if depth > 0 {
		args = append(args, "--depth", strconv.Itoa(depth))
	}
	f.git(root, append(args, "file://"+f.origin, dir)...)
	// --no-tags leaves a setting that stops git following tags in every later
	// fetch, which a developer's clone or CI's checkout does not have.
	f.git(dir, "config", "--unset", "remote.origin.tagOpt")
	script = installFromScripts(t, dir, "fetch-release-tag")
	return script, dir
}

// Criterion 14 and the note on depth: the highest full version's tag, alone,
// in a full clone (which stays full) and in a shallow one.
func TestFetchReleaseTagFetchesTheHighestFullVersionAlone(t *testing.T) {
	t.Parallel()
	for _, shallow := range []bool{false, true} {
		t.Run(fmt.Sprintf("shallow=%v", shallow), func(t *testing.T) {
			f := newTagged(t, "v2027.3.9", "v2027.3.10", "v2027.4.1-rc.1")
			// A candidate on the same commit: git would follow it along with
			// the tag asked for, unless told not to.
			f.tag("v2027.3.10-rc.1", f.commits[1])
			f.pushTag("v2027.3.10-rc.1")
			script, dir := f.clone(t, shallow)
			if got := f.git(dir, "rev-parse", "--is-shallow-repository"); got != fmt.Sprint(shallow) {
				t.Fatalf("clone is shallow: %s", got)
			}
			res := run(dir, f.env(), "", script)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got := strings.TrimSpace(res.stdout); got != "v2027.3.10" {
				t.Errorf("printed %q; want v2027.3.10", got)
			}
			if got := f.git(dir, "rev-parse", "v2027.3.10^{commit}"); got != f.commits[1] {
				t.Errorf("v2027.3.10 is %s; want %s", got, f.commits[1])
			}
			if tags := f.git(dir, "tag", "--list"); tags != "v2027.3.10" {
				t.Errorf("tags after the run: %q; want only v2027.3.10", tags)
			}
			if got := f.git(dir, "rev-parse", "--is-shallow-repository"); got != fmt.Sprint(shallow) {
				t.Errorf("shallow after the run is %s; want %v", got, shallow)
			}
		})
	}
}

// runFetch runs the script in a clone and returns the version it printed.
func runFetch(t *testing.T, f *fetchRepos, script, dir string) string {
	t.Helper()
	res := run(dir, f.env(), "", script)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	return strings.TrimSpace(res.stdout)
}

// Criterion 14 with annotated tags, which ls-remote lists twice: the highest
// full version is found and fetched, and resolves to the right commit.
func TestFetchReleaseTagAnnotatedTags(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("depth=%d", depth), func(t *testing.T) {
			f := newTaggedAs(t, true, "v2027.3.9", "v2027.3.10", "v2027.4.1-rc.1")
			script, dir := f.cloneDepth(t, depth)
			if got := f.git(dir, "rev-parse", "--is-shallow-repository"); got != fmt.Sprint(depth > 0) {
				t.Fatalf("the clone is shallow: %s; want %v", got, depth > 0)
			}
			if got := runFetch(t, f, script, dir); got != "v2027.3.10" {
				t.Errorf("printed %q; want v2027.3.10", got)
			}
			if got := f.git(dir, "rev-parse", "v2027.3.10^{commit}"); got != f.commits[1] {
				t.Errorf("v2027.3.10 is %s; want %s", got, f.commits[1])
			}
			if tags := f.git(dir, "tag", "--list"); tags != "v2027.3.10" {
				t.Errorf("tags after the run: %q; want only v2027.3.10", tags)
			}
		})
	}
}

// Criterion 14 and the history: in a checkout at depth 2, as CI's is, the
// fetch leaves HEAD's parent in place whether the tag names HEAD or its parent.
func TestFetchReleaseTagKeepsTheCheckoutsHistory(t *testing.T) {
	t.Parallel()
	for _, annotated := range []bool{false, true} {
		for _, onHead := range []bool{true, false} {
			t.Run(fmt.Sprintf("annotated=%v/onHead=%v", annotated, onHead), func(t *testing.T) {
				// Three commits, so that a clone at depth 2 is shallow.
				f := newTaggedAs(t, annotated, "v2027.3.8", "v2027.3.9")
				tip, parent := f.commits[2], f.commits[1]
				tagged := parent
				if onHead {
					tagged = tip
					f.publish("v2027.3.10", tip)
					f.publish("v2027.3.10-rc.1", tip)
				} else {
					f.publish("v2027.3.10", parent)
				}
				script, dir := f.cloneDepth(t, 2)
				if got := f.git(dir, "rev-parse", "--is-shallow-repository"); got != "true" {
					t.Fatalf("the clone is shallow: %s; want true", got)
				}
				if got := runFetch(t, f, script, dir); got != "v2027.3.10" {
					t.Errorf("printed %q; want v2027.3.10", got)
				}
				if got := f.git(dir, "rev-parse", "v2027.3.10^{commit}"); got != tagged {
					t.Errorf("v2027.3.10 is %s; want %s", got, tagged)
				}
				if got := f.git(dir, "rev-parse", "--verify", "HEAD^1"); got != parent {
					t.Errorf("HEAD^1 is %s; want %s", got, parent)
				}
				if tags := f.git(dir, "tag", "--list"); tags != "v2027.3.10" {
					t.Errorf("tags after the run: %q; want only v2027.3.10", tags)
				}
			})
		}
	}
}

// Criterion 14: a tag on a commit the shallow clone does not hold is fetched.
func TestFetchReleaseTagFetchesACommitTheCloneLacks(t *testing.T) {
	t.Parallel()
	f := newTagged(t, "v2027.3.9")
	script, dir := f.cloneDepth(t, 1)
	if got := f.git(dir, "rev-parse", "--is-shallow-repository"); got != "true" {
		t.Fatalf("the clone is shallow: %s; want true", got)
	}
	newer := f.commit()
	f.pushMain()
	f.publish("v2027.3.10", newer)
	if got := runFetch(t, f, script, dir); got != "v2027.3.10" {
		t.Errorf("printed %q; want v2027.3.10", got)
	}
	if got := f.git(dir, "rev-parse", "v2027.3.10^{commit}"); got != newer {
		t.Errorf("v2027.3.10 is %s; want %s", got, newer)
	}
	if tags := f.git(dir, "tag", "--list"); tags != "v2027.3.10" {
		t.Errorf("tags after the run: %q; want only v2027.3.10", tags)
	}
}

// Criterion 15: no full version on origin, an unreachable origin, and an
// argument.
func TestFetchReleaseTagErrors(t *testing.T) {
	t.Parallel()
	for name, tags := range map[string][]string{"no tags": nil, "candidate only": {"v2027.3.2-rc.1"}} {
		t.Run(name, func(t *testing.T) {
			f := newTagged(t, tags...)
			script, dir := f.clone(t, false)
			res := run(dir, f.env(), "", script)
			if res.code != 1 {
				t.Errorf("exit %d; want 1", res.code)
			}
			mustContain(t, strings.ToLower(output(res)), "version")
		})
	}
	t.Run("unreachable origin", func(t *testing.T) {
		f := newTagged(t, "v2027.3.9")
		script, dir := f.clone(t, false)
		f.git(dir, "remote", "set-url", "origin", filepath.Join(filepath.Dir(f.dir), "missing.git"))
		res := run(dir, f.env(), "", script)
		if res.code == 0 {
			t.Errorf("exit 0; want non-zero")
		}
		if out := strings.ToLower(output(res)); strings.Contains(out, "no full version") {
			t.Errorf("output %q claims origin has no version; it could not be reached", out)
		}
	})
	t.Run("argument", func(t *testing.T) {
		f := newTagged(t, "v2027.3.9")
		script, dir := f.clone(t, false)
		if res := run(dir, f.env(), "", script, "v2027.3.9"); res.code != 2 {
			t.Errorf("exit %d; want 2", res.code)
		}
	})
}
