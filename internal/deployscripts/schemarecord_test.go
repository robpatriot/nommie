package deployscripts_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Commit times are srEpoch plus a small number.
const srEpoch = 1_700_000_000

// srRepo is a repository whose commits each hold a first migration and the
// queries of a version, with the walk's scripts and the real sqlc.
type srRepo struct {
	*repo
	t   *testing.T
	bin string
}

func srNew(t *testing.T) *srRepo {
	t.Helper()
	r := newRepo(t)
	bin := filepath.Join(filepath.Dir(r.dir), "bin")
	r.extra = goEnvironment(t, bin)
	for _, name := range []string{"schema-record", "check-removals"} {
		installFromScripts(t, r.dir, name)
	}
	// As GitHub allows: a fetch may leave files out.
	r.git(r.origin, "config", "uploadpack.allowFilter", "true")
	return &srRepo{repo: r, t: t, bin: bin}
}

func (x *srRepo) write(rel, content string) {
	x.t.Helper()
	writeFile(x.t, filepath.Join(x.dir, rel), content)
}

// commitAt commits these queries and this first migration at srEpoch+at.
func (x *srRepo) commitAt(at int, queries, first string) string {
	x.t.Helper()
	x.write(firstFile, first)
	x.write(queryFile, queries)
	return x.commitTree(at)
}

// commitTree commits the working tree as it is at srEpoch+at.
func (x *srRepo) commitTree(at int) string {
	x.t.Helper()
	x.counter++
	x.git(x.dir, "add", "-A")
	date := fmt.Sprintf("%d +0000", srEpoch+at)
	res := run(x.dir, append(x.env(), "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date), "",
		"git", "commit", "--quiet", "--allow-empty", "-m", "commit "+strconv.Itoa(x.counter))
	if res.code != 0 {
		x.t.Fatalf("git commit: %s", res.stderr)
	}
	return x.git(x.dir, "rev-parse", "HEAD")
}

// good is a commit whose queries compile against migration0001, and bad one
// whose queries do not.
func (x *srRepo) good(at int) string { return x.commitAt(at, queriesAll, migration0001) }
func (x *srRepo) bad(at int) string  { return x.commitAt(at, queriesWithGhost, migration0001) }

// other is a commit with a first migration that differs from migration0001.
func (x *srRepo) other(at int) string {
	return x.commitAt(at, queriesAll, migration0001+"\n-- as it was\n")
}

// release tags a commit, pushes the tag and keeps it in the checkout.
func (x *srRepo) release(version, commit string) {
	x.t.Helper()
	x.tag(version, commit)
	x.pushTag(version)
}

// releaseElsewhere puts a tag on origin that the checkout does not hold.
func (x *srRepo) releaseElsewhere(version, commit string) {
	x.t.Helper()
	x.release(version, commit)
	x.git(x.dir, "tag", "-d", version)
}

func (x *srRepo) record(args ...string) result {
	return run(x.dir, x.env(), "", filepath.Join(x.dir, "scripts", "schema-record"), args...)
}

func srWantRecord(t *testing.T, res result, want string) {
	t.Helper()
	if res.code != 0 {
		t.Fatalf("exit %d, want 0; output %q", res.code, output(res))
	}
	if res.stdout != want+"\n" {
		t.Errorf("stdout %q, want %q; stderr %q", res.stdout, want+"\n", res.stderr)
	}
}

func srAt(at int, name, reason string) string {
	return fmt.Sprintf("%d %s %s", srEpoch+at, name, reason)
}

const srAll = "0 all history"

// Criteria 1, 2 and 6: each way the walk ends, and the boundary it leaves.
func TestSchemaRecordBoundaryAndReason(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// setup makes the tagged commits; HEAD is committed after, at 9000.
		setup func(x *srRepo)
		want  string
	}{
		{"no tags", func(x *srRepo) { x.good(1000) }, srAll},
		{"every tag passes", func(x *srRepo) {
			x.release("v2027.1.1", x.good(1000))
			x.release("v2027.2.1-rc.1", x.good(2000))
		}, srAll},
		{"removal", func(x *srRepo) {
			x.release("v2027.1.1", x.good(1000))
			x.release("v2027.2.1", x.bad(2000))
			// A candidate passes and is the oldest that does.
			x.release("v2027.3.1-rc.1", x.good(3000))
			x.release("v2027.3.1", x.good(4000))
		}, srAt(3000, "v2027.3.1-rc.1", "removal")},
		{"removal at the first tag", func(x *srRepo) {
			x.release("v2027.1.1", x.good(1000))
			x.release("v2027.2.1", x.bad(2000))
		}, srAt(9000, "none", "removal")},
		{"first migration", func(x *srRepo) {
			x.release("v2027.1.1", x.good(1000))
			x.release("v2027.2.1", x.other(2000))
			x.release("v2027.3.1", x.good(3000))
		}, srAt(3000, "v2027.3.1", "first-migration")},
		{"first migration at the first tag", func(x *srRepo) {
			x.release("v2027.1.1", x.other(1000))
		}, srAt(9000, "none", "first-migration")},
		{"a tag with no first migration", func(x *srRepo) {
			// The first commit of all holds the scripts alone.
			x.release("v2027.1.1", x.commitTree(1000))
		}, srAt(9000, "none", "first-migration")},
		{"a rollback version on an old commit", func(x *srRepo) {
			x.release("v2027.1.1", x.good(1000))
			old := x.bad(2000)
			x.release("v2027.2.1", x.good(3000))
			x.release("v2027.3.1", old)
		}, srAt(3000, "v2027.2.1", "removal")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			x := srNew(t)
			tc.setup(x)
			x.good(9000)
			srWantRecord(t, x.record(), tc.want)
		})
	}
}

// Criterion 1: only tags at or before the build's commit's time are walked, the
// one at its very time among them.
func TestSchemaRecordIgnoresTagsNewerThanTheBuild(t *testing.T) {
	t.Parallel()
	x := srNew(t)
	x.release("v2027.1.1", x.good(1000))
	x.releaseElsewhere("v2027.5.1", x.bad(5001))
	x.release("v2027.6.1", x.other(6000))
	x.good(5000)
	srWantRecord(t, x.record(), srAll)

	// A tag on another commit of the build's own second is walked.
	other := x.bad(5000)
	x.good(5000)
	x.release("v2027.2.1", other)
	srWantRecord(t, x.record(), srAt(5000, "none", "removal"))
}

// Two versions on one commit: the walk passes the higher first, so the
// boundary is the lower. And two versions whose commits have one time: the
// lower failing leaves neither of them in.
func TestSchemaRecordEqualCommitTimes(t *testing.T) {
	t.Parallel()
	t.Run("two versions on one commit", func(t *testing.T) {
		t.Parallel()
		x := srNew(t)
		x.release("v2027.1.1", x.bad(1000))
		c := x.good(2000)
		x.release("v2027.2.1", c)
		x.release("v2027.3.1", c)
		x.good(9000)
		srWantRecord(t, x.record(), srAt(2000, "v2027.2.1", "removal"))
	})
	t.Run("the lower version fails", func(t *testing.T) {
		t.Parallel()
		x := srNew(t)
		x.release("v2027.2.1", x.bad(2000))
		x.release("v2027.3.1", x.good(2000))
		x.release("v2027.4.1", x.good(3000))
		x.good(9000)
		srWantRecord(t, x.record(), srAt(3000, "v2027.4.1", "removal"))
	})
}

// Criteria 1 and 2: the walk ends once the 10th full version has passed.
// Candidates do not count, nor do versions newer than the build.
func TestSchemaRecordStopsAtTheTenthFullVersion(t *testing.T) {
	t.Parallel()
	x := srNew(t)
	old := x.bad(1000)
	x.release("v2027.1.1", old)
	for i := range 10 {
		x.release(fmt.Sprintf("v2027.2.%d", i+1), x.good(2000+100*i))
		if i == 3 || i == 7 {
			x.release(fmt.Sprintf("v2027.2.%d-rc.1", i+2), x.good(2000+100*i+50))
		}
	}
	x.releaseElsewhere("v2027.9.1", x.good(8000))
	x.good(5000)
	want := srAt(2000, "v2027.2.1", "limit")
	srWantRecord(t, x.record(), want)

	// The 10th full version is the oldest tag of all.
	x.git(x.dir, "push", "--quiet", "origin", ":refs/tags/v2027.1.1")
	x.git(x.dir, "tag", "-d", "v2027.1.1")
	srWantRecord(t, x.record(), want)
}

// At the limit the other tags of the 10th version's time are compared too.
func TestSchemaRecordLimitWithEqualTimes(t *testing.T) {
	t.Parallel()
	x := srNew(t)
	x.release("v2027.1.1", x.bad(1000))
	x.release("v2027.1.2", x.bad(2000))
	x.release("v2027.1.3", x.good(2000)) // the 10th full version
	c := x.good(3000)
	for i := range 9 {
		x.release(fmt.Sprintf("v2027.2.%d", i+1), c)
	}
	x.good(9000)
	srWantRecord(t, x.record(), srAt(3000, "v2027.2.1", "removal"))
}

// Criterion 1: origin's tags are the ones walked, whatever the checkout holds,
// and criterion 4: with --tags-as-held the checkout's are. No tag is made.
func TestSchemaRecordListsOriginsTags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		setup        func(x *srRepo, good, bad string)
		origin, held string
	}{
		{"origin has a tag the checkout lacks", func(x *srRepo, good, bad string) {
			x.releaseElsewhere("v2027.1.1", bad)
		}, srAt(9000, "none", "removal"), srAll},
		{"the checkout has a tag origin lacks", func(x *srRepo, good, bad string) {
			x.tag("v2027.1.1", bad)
		}, srAll, srAt(9000, "none", "removal")},
		{"annotated tags", func(x *srRepo, good, bad string) {
			x.git(x.dir, "tag", "-a", "-m", "release", "v2027.1.1", bad)
			x.git(x.dir, "tag", "-a", "-m", "release", "v2027.2.1", good)
			x.pushTag("v2027.1.1")
			x.pushTag("v2027.2.1")
		}, srAt(2000, "v2027.2.1", "removal"), srAt(2000, "v2027.2.1", "removal")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			x := srNew(t)
			bad := x.bad(1000)
			good := x.good(2000)
			x.good(9000)
			tc.setup(x, good, bad)
			before := x.git(x.dir, "for-each-ref", "refs/tags")
			srWantRecord(t, x.record(), tc.origin)
			if after := x.git(x.dir, "for-each-ref", "refs/tags"); after != before {
				t.Errorf("the checkout's tags changed from %q to %q", before, after)
			}
			srWantRecord(t, x.record("--tags-as-held"), tc.held)
		})
	}
}

// srGitShim puts a git before the real one on the scripts' PATH. It records
// each command that asks a remote and, with failFetch, fails every fetch.
func srGitShim(t *testing.T, r *repo, bin string, failFetch bool) (log string) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(filepath.Dir(r.dir), "git.log")
	fail := ""
	if failFetch {
		fail = "for a in \"$@\"; do [ \"$a\" != fetch ] || { echo 'fatal: the fetch fails' >&2; exit 128; }; done\n"
	}
	writeFile(t, filepath.Join(bin, "git"), "#!/bin/sh\n"+
		"for a in \"$@\"; do case \"$a\" in fetch|ls-remote|clone|pull) echo \"$*\" >>'"+log+"' ;; esac; done\n"+
		fail+"exec '"+realGit+"' \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return log
}

// Criterion 4.
func TestSchemaRecordWithoutOrigin(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) *srRepo {
		x := srNew(t)
		x.release("v2027.1.1", x.bad(1000))
		x.good(9000)
		return x
	}
	t.Run("origin unreachable", func(t *testing.T) {
		t.Parallel()
		x := setup(t)
		x.git(x.dir, "remote", "set-url", "origin", filepath.Join(filepath.Dir(x.dir), "missing.git"))
		res := x.record()
		if res.code == 0 || res.stdout != "" {
			t.Errorf("exit %d, stdout %q; want a failure and no record", res.code, res.stdout)
		}
		mustContain(t, res.stderr, "--tags-as-held")
		srWantRecord(t, x.record("--tags-as-held"), srAt(9000, "none", "removal"))
	})
	t.Run("a tag's commits cannot be fetched", func(t *testing.T) {
		t.Parallel()
		x := setup(t)
		// A commit only origin has, so that it must be fetched.
		other := filepath.Join(filepath.Dir(x.dir), "other")
		x.pushMain()
		x.git(x.dir, "clone", "--quiet", x.origin, other)
		x.git(other, "commit", "--quiet", "--allow-empty", "-m", "elsewhere")
		x.git(other, "tag", "v2027.2.1")
		x.git(other, "push", "--quiet", "origin", "refs/tags/v2027.2.1")
		srGitShim(t, x.repo, x.bin, true)
		res := x.record()
		if res.code == 0 || res.stdout != "" {
			t.Errorf("exit %d, stdout %q; want a failure and no record", res.code, res.stdout)
		}
		mustContain(t, res.stderr, "--tags-as-held")
	})
}

// srClone clones origin without its tags, at a depth, and returns the clone as
// a repository to run the script in.
func (x *srRepo) srClone(depth int) *srRepo {
	x.t.Helper()
	dir := filepath.Join(filepath.Dir(x.dir), "clone")
	x.git(filepath.Dir(x.dir), "clone", "--quiet", "--no-tags", "--depth", strconv.Itoa(depth), "file://"+x.origin, dir)
	x.git(dir, "config", "--unset", "remote.origin.tagOpt")
	r := *x.repo
	r.dir = dir
	return &srRepo{repo: &r, t: x.t, bin: x.bin}
}

// The walk leaves a shallow checkout, as CI's is, the history it held, and
// does not make it a partial clone. The tags are annotated: their commits and
// files are fetched by the tags' names.
func TestSchemaRecordKeepsTheCheckoutsHistory(t *testing.T) {
	t.Parallel()
	x := srNew(t)
	tag := func(version, commit string) {
		x.git(x.dir, "tag", "-a", "-m", "release", version, commit)
		x.pushTag(version)
	}
	c1 := x.bad(1000)
	c2 := x.good(2000)
	c3 := x.good(3000)
	x.good(9000)
	x.pushMain()
	tag("v2027.1.1", c1)
	tag("v2027.2.1", c2)
	tag("v2027.3.1", c3) // HEAD's parent
	clone := x.srClone(2)
	// A version on a branch the clone has never seen.
	x.git(x.dir, "checkout", "--quiet", "-b", "side", c3)
	tag("v2027.4.1", x.good(4000))

	state := func() (history, shallow, parent string) {
		return clone.git(clone.dir, "rev-list", "HEAD"),
			clone.git(clone.dir, "rev-parse", "--is-shallow-repository"),
			clone.git(clone.dir, "rev-parse", "--verify", "HEAD^")
	}
	history, shallow, parent := state()
	if shallow != "true" || parent != c3 {
		t.Fatalf("the clone: shallow %s, HEAD^ %s", shallow, parent)
	}
	for range 2 {
		srWantRecord(t, clone.record(), srAt(2000, "v2027.2.1", "removal"))
		h, s, p := state()
		if h != history || s != shallow || p != parent {
			t.Errorf("history %q, shallow %s, HEAD^ %s; want %q, %s, %s", h, s, p, history, shallow, parent)
		}
		config := strings.ToLower(clone.git(clone.dir, "config", "--local", "--list"))
		for _, word := range []string{"promisor", "partialclone", "filter="} {
			if strings.Contains(config, word) {
				t.Errorf("the clone's config gained %q: %q", word, config)
			}
		}
	}
}

// The queries are compiled against the working tree's migrations, committed or
// not.
func TestSchemaRecordComparesWithTheWorkingTree(t *testing.T) {
	t.Parallel()
	x := srNew(t)
	x.release("v2027.1.1", x.good(1000))
	x.good(9000)
	x.write(secondFile, dropColumn)
	srWantRecord(t, x.record(), srAt(9000, "none", "removal"))
}

// srBuild is a repository that scripts/build-images runs in, with stand-ins for
// docker and `go build` that record each build.
type srBuild struct {
	*srRepo
	bakes, gits string
	// compiles records each `go build`, and baked what bake was given.
	compiles, baked string
	// set is added to the script's environment, over what is there.
	set []string
}

// srGoBuild puts a go before goEnvironment's on PATH that stands in for `go
// build`, since the repository has no cmd/, and passes every other command on.
// It records its arguments and settings, writes a file for each program, and
// fails at the program GO_FAIL names.
func srGoBuild(t *testing.T, bin string) (log string) {
	t.Helper()
	log = filepath.Join(filepath.Dir(bin), "compile.log")
	other := filepath.Join(bin, "go-other")
	if err := os.Rename(filepath.Join(bin, "go"), other); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(bin, "go"), `#!/bin/sh
[ "$1" = build ] || exec '`+other+`' "$@"
{
  echo build
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
  for v in GOENV GOFLAGS GOWORK GOEXPERIMENT GOFIPS140 GOOS GOARCH GOAMD64 GOARM64 GOTOOLCHAIN CGO_ENABLED GOCACHE GOMODCACHE GOPATH GOPROXY; do
    eval "value=\${$v-UNSET}"
    printf 'env=%s=%s\n' "$v" "$value"
  done
} >>'`+log+`'
echo 'the stand-in go build writes to standard output'
out= prev=
for a in "$@"; do [ "$prev" != -o ] || out=$a; prev=$a; done
for a in "$@"; do
  case "$a" in
    ./cmd/*)
      [ "$a" != "$GO_FAIL" ] || exit 1
      mkdir -p "$out" && echo program >"$out/${a##*/}" ;;
  esac
done
`)
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	return log
}

// srNewBuild makes the repository. No image is on the machine.
func srNewBuild(t *testing.T) *srBuild {
	t.Helper()
	x := srNew(t)
	installFromScripts(t, x.dir, "build-images")
	// In a fresh HOME go starts a detached telemetry process, which goes on
	// writing under it after the script has ended, so that removing the test's
	// folder fails.
	writeFile(t, filepath.Join(x.home, ".config", "go", "telemetry", "mode"), "off")
	x.write("go.mod", "module example.invalid/x\n\ngo 1.26\n")
	x.write(".nvmrc", "24\n")
	x.write("web/package.json", "{\"packageManager\": \"pnpm@10.0.0\"}\n")
	x.write("deploy/Dockerfile.caddy", "FROM scratch\n")
	x.write("deploy/registry", "registry.invalid/x\n")
	bakes := filepath.Join(filepath.Dir(x.dir), "bake.log")
	baked := filepath.Join(filepath.Dir(x.dir), "baked.log")
	writeFile(t, filepath.Join(x.bin, "docker"), "#!/bin/sh\n"+
		"case \"$1 $2\" in\n"+
		"'image inspect') exit 1 ;;\n"+
		"'buildx bake') printf '%s|%s|%s|%s\\n' \"$SERVES_FROM\" \"$TAGS_AS_HELD\" \"$COMMIT_TIME\" \"$*\" >>'"+bakes+"'\n"+
		"  { printf 'GO_BINARIES=%s\\nIMAGE_TAG=%s\\n' \"$GO_BINARIES\" \"$IMAGE_TAG\"\n"+
		"    for a in \"$@\"; do printf 'arg=%s\\n' \"$a\"; done\n"+
		"    [ ! -d \"$GO_BINARIES\" ] || (cd \"$GO_BINARIES\" && find . -type f | sed 's/^/file=/')\n"+
		"  } >>'"+baked+"' ;;\n"+
		"*) echo \"unexpected: docker $*\" >&2; exit 64 ;;\n"+
		"esac\n")
	if err := os.Chmod(filepath.Join(x.bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &srBuild{srRepo: x, bakes: bakes, baked: baked, compiles: srGoBuild(t, x.bin), gits: srGitShim(t, x.repo, x.bin, false)}
}

func (b *srBuild) build(args ...string) result {
	return run(b.dir, append(b.env(), b.set...), "", filepath.Join(b.dir, "scripts", "build-images"), args...)
}

func srRead(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(body)
}

// wantBake checks the one build made: what it was given and that the backend
// and the deployer were among its targets.
func (b *srBuild) wantBake(res result, serves, asHeld string, at int) {
	b.t.Helper()
	wantExit(b.t, res, 0)
	lines := strings.Split(strings.TrimSuffix(srRead(b.t, b.bakes), "\n"), "\n")
	if len(lines) != 1 {
		b.t.Fatalf("builds %q, want one; output %q", lines, output(res))
	}
	fields := strings.SplitN(lines[0], "|", 4)
	want := []string{serves, asHeld, strconv.Itoa(srEpoch + at)}
	if !slices.Equal(fields[:3], want) {
		b.t.Errorf("SERVES_FROM, TAGS_AS_HELD, COMMIT_TIME = %q, want %q", fields[:3], want)
	}
	args := strings.Fields(fields[3])
	for _, target := range []string{"backend", "deployer"} {
		if !slices.Contains(args, target) {
			b.t.Errorf("docker %q does not build %s", fields[3], target)
		}
	}
}

// Criteria 1, 3, 4 and 6: the record reaches the build.
func TestBuildImagesPassesTheRecordToTheBuild(t *testing.T) {
	t.Parallel()
	t.Run("from origin's tags", func(t *testing.T) {
		t.Parallel()
		b := srNewBuild(t)
		b.releaseElsewhere("v2027.1.1", b.bad(1000))
		b.releaseElsewhere("v2027.2.1", b.good(2000))
		head := b.good(9000)
		res := b.build()
		b.wantBake(res, srAt(2000, "v2027.2.1", "removal"), "no", 9000)
		if res.stdout != head+"\n" {
			t.Errorf("stdout %q, want the tag %s alone", res.stdout, head)
		}
	})
	t.Run("tags as held, origin unreachable", func(t *testing.T) {
		t.Parallel()
		b := srNewBuild(t)
		b.tag("v2027.1.1", b.bad(1000))
		b.good(9000)
		b.git(b.dir, "remote", "set-url", "origin", filepath.Join(filepath.Dir(b.dir), "missing.git"))
		b.wantBake(b.build("--tags-as-held"), srAt(9000, "none", "removal"), "yes", 9000)
		if asked := srRead(t, b.gits); asked != "" {
			t.Errorf("git asked a remote: %q", asked)
		}
	})
}

// Criterion 4: without origin the build fails before anything is built.
func TestBuildImagesFailsWithoutOrigin(t *testing.T) {
	t.Parallel()
	b := srNewBuild(t)
	b.good(9000)
	b.git(b.dir, "remote", "set-url", "origin", filepath.Join(filepath.Dir(b.dir), "missing.git"))
	res := b.build()
	if res.code == 0 {
		t.Errorf("exit 0, want a failure; output %q", output(res))
	}
	mustContain(t, res.stderr, "--tags-as-held")
	if bakes := srRead(t, b.bakes); bakes != "" {
		t.Errorf("built %q, want nothing", bakes)
	}
}
