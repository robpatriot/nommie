package deployscripts_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// highest runs deploy/scripts/highest-version and deploy/scripts/check-version
// as installed in a temporary folder.
type highest struct {
	script, check, home string
}

func newHighest(tb testing.TB) *highest {
	tb.Helper()
	dir := tb.TempDir()
	return &highest{
		script: installScript(tb, dir, "highest-version"),
		check:  installScript(tb, dir, "check-version"),
		home:   tb.TempDir(),
	}
}

func (h *highest) of(stdin string, args ...string) result {
	return run(h.home, baseEnv(h.home), stdin, h.script, args...)
}

func (h *highest) accepted(name string) bool {
	return run(h.home, baseEnv(h.home), "", h.check, name).code == 0
}

func lines(names ...string) string {
	if len(names) == 0 {
		return ""
	}
	return strings.Join(names, "\n") + "\n"
}

// Criteria 1, 2 and 3: worked examples, each given in the order written and in
// the reverse order.
func TestHighestVersionExamples(t *testing.T) {
	t.Parallel()
	h := newHighest(t)
	commit := "0123456789abcdef0123456789abcdef01234567"
	cases := []struct {
		name    string
		accepts string
		names   []string
		want    string
	}{
		{"the later of two", "candidates", []string{"v2027.3.1", "v2027.3.2"}, "v2027.3.2"},
		{"one alone", "candidates", []string{"v2026.12.7"}, "v2026.12.7"},
		{"others passed over", "candidates", []string{commit, "latest", "v2027.3", "v2026.12.7", "main"}, "v2026.12.7"},
		{"others above passed over", "candidates", []string{"v2030.1", "v2030", "v9999.99.99", "v2026.12.7"}, "v2026.12.7"},
		{"month as a number", "candidates", []string{"v2027.10.1", "v2027.9.3"}, "v2027.10.1"},
		{"month 12 above 2", "candidates", []string{"v2027.12.1", "v2027.2.9"}, "v2027.12.1"},
		{"year above month", "candidates", []string{"v2028.1.1", "v2027.12.9"}, "v2028.1.1"},
		{"count as a number", "candidates", []string{"v2027.3.10", "v2027.3.9"}, "v2027.3.10"},
		{"count over month", "candidates", []string{"v2027.4.1", "v2027.3.50"}, "v2027.4.1"},
		{"candidate number as a number", "candidates", []string{"v2027.3.1-rc.10", "v2027.3.1-rc.9"}, "v2027.3.1-rc.10"},
		{"a full version above its candidates", "candidates", []string{"v2027.3.1-rc.10", "v2027.3.1", "v2027.3.1-rc.9"}, "v2027.3.1"},
		{"a candidate of the next version above a full one", "candidates", []string{"v2027.3.1", "v2027.3.2-rc.1"}, "v2027.3.2-rc.1"},
		{"a candidate above an older version's candidates", "candidates", []string{"v2027.3.1-rc.99", "v2027.3.2-rc.1"}, "v2027.3.2-rc.1"},
		{"releases passes over candidates", "releases", []string{"v2027.3.1", "v2027.3.2-rc.1"}, "v2027.3.1"},
		{"releases with only candidates", "releases", []string{"v2027.3.1-rc.1", "v2027.3.2-rc.2"}, ""},
		{"releases, the higher is a full version", "releases", []string{"v2027.3.1-rc.5", "v2027.3.1", "v2027.2.4"}, "v2027.3.1"},
		{"no names", "candidates", nil, ""},
		{"no names, releases", "releases", nil, ""},
		{"only other names", "candidates", []string{commit, "latest", "v2027.3"}, ""},
		{"near misses are passed over", "candidates", []string{
			"v2027.13.1", "v2027.3.0", "v2027.03.1", "v02027.3.1", "v2027.3.1-rc.0", "v2027.3.1-rc",
			"v2027.3.1-rc.01", "V2027.3.1", "2027.3.1", "v2027.3.1-beta.1", "v2027.3.1 ", " v2027.3.1",
			"v2027.0.1", "v202.3.1", "v20277.3.1", "v2027.3.1-rc.1-rc.1", "v2027.3.1.1", "",
			"v2020.1.1",
		}, "v2020.1.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reversed := slices.Clone(c.names)
			slices.Reverse(reversed)
			for _, order := range [][]string{c.names, reversed} {
				res := h.of(lines(order...), c.accepts)
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				want := ""
				if c.want != "" {
					want = c.want + "\n"
				}
				if res.stdout != want {
					t.Errorf("in order %v: stdout %q; want %q", order, res.stdout, want)
				}
			}
		})
	}
}

type semver struct{ year, month, count, rc int } // rc 0 is a full version

func (v semver) String() string {
	if v.rc == 0 {
		return fmt.Sprintf("v%d.%d.%d", v.year, v.month, v.count)
	}
	return fmt.Sprintf("v%d.%d.%d-rc.%d", v.year, v.month, v.count, v.rc)
}

// above reports whether a is above b: by year, month and count as numbers,
// and for one version a full one above any candidate, candidates by number.
func (a semver) above(b semver) bool {
	rank := func(v semver) int {
		if v.rc == 0 {
			return math.MaxInt
		}
		return v.rc
	}
	for _, pair := range [][2]int{{a.year, b.year}, {a.month, b.month}, {a.count, b.count}, {rank(a), rank(b)}} {
		if pair[0] != pair[1] {
			return pair[0] > pair[1]
		}
	}
	return false
}

// Criteria 1 to 4 as a property: whatever the names and their order, the
// answer is the highest version, by the order of the specification.
func TestHighestVersionIsTheHighestInAnyOrder(t *testing.T) {
	t.Parallel()
	h := newHighest(t)
	versionGen := rapid.Custom(func(rt *rapid.T) semver {
		return semver{
			year:  rapid.SampledFrom([]int{2026, 2027, 2100}).Draw(rt, "year"),
			month: rapid.SampledFrom([]int{1, 2, 9, 10, 12}).Draw(rt, "month"),
			count: rapid.SampledFrom([]int{1, 2, 9, 10, 11, 99, 100}).Draw(rt, "count"),
			rc:    rapid.SampledFrom([]int{0, 0, 1, 2, 9, 10, 11, 99, 100}).Draw(rt, "rc"),
		}
	})
	junkGen := rapid.SampledFrom([]string{
		"latest", "main", "v2027.3", "v2027.13.1", "v2027.3.0", "v2027.03.1", "v2099.12.99-rc.0",
		"0123456789abcdef0123456789abcdef01234567", "sha-abc", "v9999.12.99-beta.1", "",
	})
	rapid.Check(t, func(rt *rapid.T) {
		versions := rapid.SliceOfN(versionGen, 0, 10).Draw(rt, "versions")
		junk := rapid.SliceOfN(junkGen, 0, 5).Draw(rt, "junk")
		var names []string
		for _, v := range versions {
			names = append(names, v.String())
		}
		names = append(names, junk...)
		offset := 0
		if len(names) > 0 {
			offset = rapid.IntRange(0, len(names)-1).Draw(rt, "rotation")
		}
		names = append(names[offset:], names[:offset]...)
		if rapid.Bool().Draw(rt, "reversed") {
			slices.Reverse(names)
		}
		for _, accepts := range []string{"candidates", "releases"} {
			want := ""
			var best *semver
			for _, v := range versions {
				if accepts == "releases" && v.rc != 0 {
					continue
				}
				if best == nil || v.above(*best) {
					best = &v
				}
			}
			if best != nil {
				want = best.String() + "\n"
			}
			res := h.of(lines(names...), accepts)
			if res.code != 0 || res.stdout != want {
				rt.Fatalf("%s of %q: exit %d, stdout %q; want %q", accepts, names, res.code, res.stdout, want)
			}
		}
	})
}

// Criterion 4: a name counts as a version exactly when
// deploy/scripts/check-version accepts it.
func TestHighestVersionCountsWhatCheckVersionAccepts(t *testing.T) {
	t.Parallel()
	h := newHighest(t)
	nameGen := rapid.OneOf(
		rapid.SampledFrom([]string{
			"v2027.3.1", "v2027.3.1-rc.2", "v2027.12.10", "v2027.13.1", "v2027.0.1", "v2027.3.0", "v2027.03.1",
			"v2027.3.1-rc.0", "v2027.3.1-rc.01", "v2027.3", "latest", "V2027.3.1", "v2027.3.1 ", " v2027.3.1",
			"v1234.1.1", "v0123.1.1", "v12345.1.1", "v2027.3.1-rc", "v2027.3.1-RC.1", "",
		}),
		rapid.StringMatching(`v[0-9]{1,5}\.[0-9]{1,3}\.[0-9]{1,3}(-rc\.[0-9]{1,3})?`),
		rapid.StringMatching(`[ -~]{0,12}`),
	)
	rapid.Check(t, func(rt *rapid.T) {
		name := nameGen.Draw(rt, "name")
		isVersion := h.accepted(name)
		isCandidate := strings.Contains(name, "-rc.")
		for accepts, counts := range map[string]bool{"candidates": isVersion, "releases": isVersion && !isCandidate} {
			res := h.of(name+"\n", accepts)
			want := ""
			if counts {
				want = name + "\n"
			}
			if res.code != 0 || res.stdout != want {
				rt.Fatalf("%s of %q: exit %d, stdout %q; want %q (check-version accepts: %v)", accepts, name, res.code, res.stdout, want, isVersion)
			}
		}
	})
}

// Criterion 4: any other argument, or none, is a usage error.
func TestHighestVersionUsage(t *testing.T) {
	t.Parallel()
	h := newHighest(t)
	for _, args := range [][]string{
		nil, {"latest"}, {"Candidates"}, {"release"}, {""}, {"candidates", "releases"}, {"releases", "extra"}, {"--help"}, {"-h"},
	} {
		res := h.of("v2027.3.1\n", args...)
		if res.code != 2 {
			t.Errorf("args %q: exit %d; want 2", args, res.code)
		}
		if res.stdout != "" {
			t.Errorf("args %q: stdout %q; want nothing", args, res.stdout)
		}
	}
}
