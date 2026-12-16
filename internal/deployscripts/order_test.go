package deployscripts_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func orderIn(r *repo, running, target string) result {
	return run(r.dir, r.env(), "", r.dir+"/deploy/order", running, target)
}

func wantWord(t *testing.T, res result, word string) {
	t.Helper()
	if res.code != 0 || strings.TrimSpace(res.stdout) != word {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and %q", res.code, res.stdout, res.stderr, word)
	}
}

// Criterion 5, and the descendant case of 6, over every pair of a linear
// history.
func TestOrderLinearHistory(t *testing.T) {
	r := newRepo(t)
	installScript(t, r.dir, "order")
	var commits []string
	for range 6 {
		commits = append(commits, r.commit())
	}
	rapid.Check(t, func(rt *rapid.T) {
		running := rapid.IntRange(0, len(commits)-1).Draw(rt, "running")
		target := rapid.IntRange(0, len(commits)-1).Draw(rt, "target")
		want := "ordinary"
		if target < running {
			want = "rollback"
		}
		res := orderIn(r, commits[running], commits[target])
		if res.code != 0 || strings.TrimSpace(res.stdout) != want {
			rt.Fatalf("running #%d target #%d: exit %d, stdout %q, stderr %q; want %q",
				running, target, res.code, res.stdout, res.stderr, want)
		}
	})
}

func TestOrderOtherLineOfHistoryIsOrdinary(t *testing.T) {
	r := newRepo(t)
	installScript(t, r.dir, "order")
	base := r.commit()
	a := r.commit()
	r.git(r.dir, "checkout", "--quiet", "-b", "side", base)
	b := r.commit()
	wantWord(t, orderIn(r, a, b), "ordinary")
	wantWord(t, orderIn(r, b, a), "ordinary")
}

func TestOrderEmptyOrNotACommitIsOrdinary(t *testing.T) {
	r := newRepo(t)
	installScript(t, r.dir, "order")
	older := r.commit()
	newer := r.commit()
	cases := map[string][2]string{
		"empty running (first deploy)": {"", older},
		"empty target":                 {newer, ""},
		"both empty":                   {"", ""},
		"dirty running":                {newer + "-dirty-20261216T101010", older},
		"dirty target":                 {newer, older + "-dirty-20261216T101010"},
		"short commit":                 {newer, older[:12]},
		"not hex":                      {newer, "latest"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { wantWord(t, orderIn(r, c[0], c[1]), "ordinary") })
	}
}

// Criterion 7.
func TestOrderUnknownWhenGitCannotCompare(t *testing.T) {
	r := newRepo(t)
	installScript(t, r.dir, "order")
	have := r.commit()
	missing := strings.Repeat("0", 40)
	t.Run("repository lacks the target", func(t *testing.T) { wantWord(t, orderIn(r, have, missing), "unknown") })
	t.Run("repository lacks the running commit", func(t *testing.T) { wantWord(t, orderIn(r, missing, have), "unknown") })

	t.Run("script in no repository", func(t *testing.T) {
		bare := t.TempDir()
		path := installScript(t, bare, "order")
		other := strings.Repeat("1", 40)
		res := run(bare, r.env(), "", path, have, other)
		wantWord(t, res, "unknown")
	})
}
