package deployscripts_test

import (
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// orderIn runs deploy/scripts/order in a folder that is no git repository.
func orderIn(t testing.TB, args ...string) result {
	t.Helper()
	dir := t.TempDir()
	path := installScript(t, dir, "order")
	return run(dir, baseEnv(dir), "", path, args...)
}

func wantWord(t *testing.T, res result, word string) {
	t.Helper()
	if res.code != 0 || strings.TrimSpace(res.stdout) != word {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and %q", res.code, res.stdout, res.stderr, word)
	}
}

// Criterion 11: any two times, in whole seconds, as far as the clock goes.
func TestOrderComparesTimes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := installScript(t, dir, "order")
	rapid.Check(t, func(rt *rapid.T) {
		running := rapid.Int64Range(0, 1<<40).Draw(rt, "running")
		target := rapid.Int64Range(0, 1<<40).Draw(rt, "target")
		if rapid.Bool().Draw(rt, "equal") {
			target = running
		}
		want := "ordinary"
		if target < running {
			want = "rollback"
		}
		res := run(dir, baseEnv(dir), "", path, strconv.FormatInt(running, 10), strconv.FormatInt(target, 10))
		if res.code != 0 || strings.TrimSpace(res.stdout) != want {
			rt.Fatalf("running %d target %d: exit %d, stdout %q, stderr %q; want %q",
				running, target, res.code, res.stdout, res.stderr, want)
		}
	})
}

func TestOrderExamples(t *testing.T) {
	t.Parallel()
	cases := []struct {
		running, target, want string
	}{
		{"1700000000", "1700000000", "ordinary"},
		{"1700000000", "1700000001", "ordinary"},
		{"1700000001", "1700000000", "rollback"},
		{"0", "0", "ordinary"},
		{"9", "10", "ordinary"},
		{"10", "9", "rollback"},
		{"99999999999", "100000000000", "ordinary"},
		{"100000000000", "99999999999", "rollback"},
	}
	for _, c := range cases {
		t.Run(c.running+" then "+c.target, func(t *testing.T) { wantWord(t, orderIn(t, c.running, c.target), c.want) })
	}
}

// Criterion 11: a time that is empty or not a whole number is unknown.
func TestOrderUnknown(t *testing.T) {
	t.Parallel()
	cases := map[string][2]string{
		"empty running (first deploy)": {"", "1700000000"},
		"empty target":                 {"1700000000", ""},
		"both empty":                   {"", ""},
		"a commit id":                  {"1700000000", strings.Repeat("a", 40)},
		"a word":                       {"latest", "1700000000"},
		"a fraction":                   {"1700000000", "1700000000.5"},
		"negative":                     {"-5", "1700000000"},
		"trailing letters":             {"1700000000", "1700000000s"},
		"both not numbers":             {"x", "y"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { wantWord(t, orderIn(t, c[0], c[1]), "unknown") })
	}
}

// Criterion 11: any other count of arguments exits 2.
func TestOrderWrongCountOfArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"1"}, {"1", "2", "3"}, {"1", "2", "3", "4"}} {
		if res := orderIn(t, args...); res.code != 2 {
			t.Errorf("args %q: exit %d, stdout %q; want 2", args, res.code, res.stdout)
		}
	}
}
