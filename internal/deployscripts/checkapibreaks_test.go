package deployscripts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBuf is a stand-in for buf. It records its arguments, copies the folder
// given after --against to $FAKE_BUF_COPY, prints a finding and exits with
// $FAKE_BUF_EXIT.
const fakeBuf = `#!/bin/sh
echo "$@" >> "$FAKE_BUF_LOG"
[ "$1" = breaking ] && [ "$2" = --against ] || exit 64
cp -R "$3/." "$FAKE_BUF_COPY"
echo "buf: a finding"
exit "${FAKE_BUF_EXIT:-0}"
`

type apiRepo struct {
	*repo
	script string
	log    string
	copy   string
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newAPIRepo makes a repository whose main holds proto/, buf.yaml and the
// compatibility number, pushed to its origin, with the stand-in buf on PATH.
func newAPIRepo(t *testing.T, number string) *apiRepo {
	t.Helper()
	r := newRepo(t)
	root := filepath.Dir(r.dir)
	bin := filepath.Join(root, "bin")
	writeFile(t, filepath.Join(bin, "buf"), fakeBuf)
	if err := os.Chmod(filepath.Join(bin, "buf"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &apiRepo{
		repo:   r,
		script: installFromScripts(t, r.dir, "check-api-breaks"),
		log:    filepath.Join(root, "buf.log"),
		copy:   filepath.Join(root, "bufcopy"),
	}
	if err := os.MkdirAll(a.copy, 0o755); err != nil {
		t.Fatal(err)
	}
	r.extra = []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"FAKE_BUF_LOG=" + a.log,
		"FAKE_BUF_COPY=" + a.copy,
	}
	writeFile(t, filepath.Join(r.dir, "buf.yaml"), "version: v2 # base\n")
	writeFile(t, filepath.Join(r.dir, "proto/nommie/v1/a.proto"), "// base\n")
	if number != "" {
		writeFile(t, filepath.Join(r.dir, "proto/compatibility"), number+"\n")
	}
	a.commitAll("base")
	r.pushMain()
	return a
}

func (a *apiRepo) commitAll(msg string) string {
	a.tb.Helper()
	a.git(a.dir, "add", "-A", "proto", "buf.yaml")
	a.git(a.dir, "commit", "--quiet", "--allow-empty", "-m", msg)
	return a.git(a.dir, "rev-parse", "HEAD")
}

func (a *apiRepo) setNumber(t *testing.T, content string) {
	t.Helper()
	writeFile(t, filepath.Join(a.dir, "proto/compatibility"), content)
}

// check runs the script with buf exiting as given.
func (a *apiRepo) check(bufExit string, args ...string) result {
	env := append(a.env(), "FAKE_BUF_EXIT="+bufExit)
	return run(a.dir, env, "", a.script, args...)
}

func (a *apiRepo) bufCalls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(a.log)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// Criterion 16: no break from buf passes, whether or not the number rose.
func TestCheckAPIBreaksPassesWhenBufFindsNothing(t *testing.T) {
	t.Parallel()
	for name, number := range map[string]string{"unchanged": "5\n", "raised": "6\n"} {
		t.Run(name, func(t *testing.T) {
			a := newAPIRepo(t, "5")
			a.setNumber(t, number)
			if res := a.check("0", "HEAD"); res.code != 0 {
				t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if calls := a.bufCalls(t); len(calls) != 1 || !strings.HasPrefix(calls[0], "breaking --against ") {
				t.Errorf("buf calls %q; want one `breaking --against <folder>`", calls)
			}
		})
	}
}

// Criterion 17: a break with an unchanged number fails and names the fix.
func TestCheckAPIBreaksFailsOnBreakWithSameNumber(t *testing.T) {
	t.Parallel()
	a := newAPIRepo(t, "5")
	res := a.check("100", "HEAD")
	if res.code != 1 {
		t.Errorf("exit %d; want 1", res.code)
	}
	out := res.stdout + res.stderr
	for _, want := range []string{"proto/compatibility", "scripts/generate"} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q does not name %s", out, want)
		}
	}
}

// Criterion 18: a break with a higher number passes.
func TestCheckAPIBreaksAllowsBreakWithHigherNumber(t *testing.T) {
	t.Parallel()
	a := newAPIRepo(t, "5")
	a.setNumber(t, "6\n")
	if res := a.check("100", "HEAD"); res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
}

// Criterion 19: a lower number fails, with a break or without.
func TestCheckAPIBreaksFailsWhenNumberFalls(t *testing.T) {
	t.Parallel()
	for _, bufExit := range []string{"0", "100"} {
		t.Run("buf exit "+bufExit, func(t *testing.T) {
			a := newAPIRepo(t, "5")
			a.setNumber(t, "4\n")
			if res := a.check(bufExit, "HEAD"); res.code != 1 {
				t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
			}
		})
	}
}

// Criterion 20: a base without the file counts as number 0.
func TestCheckAPIBreaksBaseWithoutNumberCountsAsZero(t *testing.T) {
	t.Parallel()
	a := newAPIRepo(t, "")
	a.setNumber(t, "1\n")
	if res := a.check("100", "HEAD"); res.code != 0 {
		t.Errorf("break with number 1 over a base without one: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
}

// Criterion 21: any other buf failure fails the check, even with a raised number.
func TestCheckAPIBreaksFailsWhenBufFails(t *testing.T) {
	t.Parallel()
	for _, bufExit := range []string{"1", "2", "3", "99", "101"} {
		t.Run("buf exit "+bufExit, func(t *testing.T) {
			a := newAPIRepo(t, "5")
			a.setNumber(t, "6\n")
			if res := a.check(bufExit, "HEAD"); res.code == 0 {
				t.Errorf("exit 0 with buf exit %s; want non-zero", bufExit)
			}
		})
	}
}

// Criterion 22: buf is handed the base commit's proto/ and buf.yaml.
func TestCheckAPIBreaksComparesWithTheBaseNotTheWorkingTree(t *testing.T) {
	t.Parallel()
	a := newAPIRepo(t, "5")
	writeFile(t, filepath.Join(a.dir, "proto/nommie/v1/a.proto"), "// changed\n")
	writeFile(t, filepath.Join(a.dir, "proto/nommie/v1/new.proto"), "// new\n")
	writeFile(t, filepath.Join(a.dir, "buf.yaml"), "version: v2 # changed\n")
	if res := a.check("0", "HEAD"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(a.copy, rel))
		if err != nil {
			t.Fatalf("the folder buf was given lacks %s: %v", rel, err)
		}
		return string(b)
	}
	if got := read("proto/nommie/v1/a.proto"); got != "// base\n" {
		t.Errorf("a.proto in the folder is %q; want the base's", got)
	}
	if got := read("buf.yaml"); got != "version: v2 # base\n" {
		t.Errorf("buf.yaml in the folder is %q; want the base's", got)
	}
	if got := read("proto/compatibility"); got != "5\n" {
		t.Errorf("compatibility in the folder is %q; want the base's", got)
	}
	if _, err := os.Stat(filepath.Join(a.copy, "proto/nommie/v1/new.proto")); err == nil {
		t.Error("a file added since the base is in the folder")
	}
}

// Criterion 22: when HEAD has moved on from the base, buf is still handed the
// base's files, not HEAD's, whether the base is named or is the merge base.
func TestCheckAPIBreaksComparesWithTheBaseNotHead(t *testing.T) {
	t.Parallel()
	assertBase := func(t *testing.T, a *apiRepo) {
		t.Helper()
		for rel, want := range map[string]string{
			"proto/nommie/v1/a.proto": "// base\n",
			"buf.yaml":                "version: v2 # base\n",
			"proto/compatibility":     "5\n",
		} {
			b, err := os.ReadFile(filepath.Join(a.copy, rel))
			if err != nil || string(b) != want {
				t.Errorf("%s in the folder is %q, %v; want the base's %q", rel, b, err, want)
			}
		}
	}
	moveOn := func(a *apiRepo) {
		writeFile(a.tb.(*testing.T), filepath.Join(a.dir, "proto/nommie/v1/a.proto"), "// head\n")
		writeFile(a.tb.(*testing.T), filepath.Join(a.dir, "buf.yaml"), "version: v2 # head\n")
		a.commitAll("head moves on")
		writeFile(a.tb.(*testing.T), filepath.Join(a.dir, "proto/nommie/v1/a.proto"), "// tree\n")
	}

	t.Run("named base", func(t *testing.T) {
		a := newAPIRepo(t, "5")
		base := a.git(a.dir, "rev-parse", "HEAD")
		moveOn(a)
		if res := a.check("0", base); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		assertBase(t, a)
	})
	t.Run("merge base", func(t *testing.T) {
		a := newAPIRepo(t, "5")
		a.git(a.dir, "checkout", "--quiet", "-b", "feature")
		moveOn(a)
		if res := a.check("0"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		assertBase(t, a)
	})
}

// Criterion 23: with no base and no origin/main, the check fails and says to fetch.
func TestCheckAPIBreaksWithoutOriginMainSaysToFetch(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	root := filepath.Dir(r.dir)
	bin := filepath.Join(root, "bin")
	writeFile(t, filepath.Join(bin, "buf"), fakeBuf)
	if err := os.Chmod(filepath.Join(bin, "buf"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.extra = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "FAKE_BUF_LOG=" + filepath.Join(root, "log"), "FAKE_BUF_COPY=" + root}
	script := installFromScripts(t, r.dir, "check-api-breaks")
	writeFile(t, filepath.Join(r.dir, "buf.yaml"), "version: v2\n")
	writeFile(t, filepath.Join(r.dir, "proto/a.proto"), "// a\n")
	writeFile(t, filepath.Join(r.dir, "proto/compatibility"), "1\n")
	r.git(r.dir, "add", "-A", "proto", "buf.yaml")
	r.git(r.dir, "commit", "--quiet", "-m", "base")

	res := run(r.dir, r.env(), "", script)
	if res.code == 0 {
		t.Error("exit 0; want non-zero")
	}
	if out := strings.ToLower(res.stdout + res.stderr); !strings.Contains(out, "fetch") {
		t.Errorf("output %q does not say to fetch", out)
	}
}

// Criterion 24: the default base is the merge base with origin/main.
func TestCheckAPIBreaksDefaultBaseIsMergeBase(t *testing.T) {
	t.Parallel()
	a := newAPIRepo(t, "5")
	a.git(a.dir, "checkout", "--quiet", "-b", "feature")
	a.git(a.dir, "checkout", "--quiet", "main")
	writeFile(t, filepath.Join(a.dir, "proto/nommie/v1/later.proto"), "// later on main\n")
	a.setNumber(t, "9\n")
	a.commitAll("main moves on")
	a.pushMain()
	a.git(a.dir, "checkout", "--quiet", "feature")

	// Against the tip of origin/main the number 5 would be lower than 9 and
	// fail; against the merge base it is equal and buf finds nothing.
	if res := a.check("0"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if _, err := os.Stat(filepath.Join(a.copy, "proto/nommie/v1/later.proto")); err == nil {
		t.Error("the folder buf was given holds a file that origin/main gained after the branch left it")
	}
	b, err := os.ReadFile(filepath.Join(a.copy, "proto/compatibility"))
	if err != nil || string(b) != "5\n" {
		t.Errorf("compatibility in the folder is %q, %v; want the merge base's 5", b, err)
	}
}

// Criterion 25: the number must be one to nine digits with no leading zero.
func TestCheckAPIBreaksRejectsMalformedNumber(t *testing.T) {
	t.Parallel()
	for _, content := range []string{"", "\n", "0\n", "01\n", "007\n", "1234567890\n", "1a\n", "-1\n", "+1\n", "1.5\n", "1 2\n", "one\n", "1\n2\n"} {
		t.Run(strings.TrimSpace(content)+"/"+strings.ReplaceAll(content, "\n", "n"), func(t *testing.T) {
			a := newAPIRepo(t, "1")
			a.setNumber(t, content)
			if res := a.check("0", "HEAD"); res.code == 0 {
				t.Errorf("number %q: exit 0; want non-zero", content)
			}
		})
	}
	for _, content := range []string{"1\n", "9\n", "10\n", "123456789\n"} {
		t.Run("valid "+strings.TrimSpace(content), func(t *testing.T) {
			a := newAPIRepo(t, "1")
			a.setNumber(t, content)
			if res := a.check("0", "HEAD"); res.code != 0 {
				t.Errorf("number %q: exit %d, stderr %q; want 0", content, res.code, res.stderr)
			}
		})
	}
}
