package version_test

import (
	"cmp"
	"math/big"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/deployer/version"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

// A name of any other form is no version: a poller would otherwise deploy an
// image that was never released.
func TestParse(t *testing.T) {
	t.Parallel()
	long := "v2027.3." + strings.Repeat("9", 40)
	for name, full := range map[string]bool{
		"v2027.3.1": true, "v1000.1.1": true, "v9999.12.99": true, long: true,
		"v2027.3.1-rc.2": false, "v2027.10.1-rc.10": false, long + "-rc." + strings.Repeat("8", 40): false,
	} {
		v, ok := version.Parse(name)
		if !ok || v.String() != name || v.Full() != full {
			t.Errorf("Parse(%q) = %q, full %v, %v; want it read, full %v", name, v.String(), v.Full(), ok, full)
		}
	}
	for _, name := range []string{
		"", commit, "latest", "main", "v2027", "v2027.3", "v2027.13.1", "v2027.0.1", "v2027.3.0", "v2027.03.1",
		"v2027.3.01", "v0123.1.1", "v02027.3.1", "v202.3.1", "v20277.3.1", "2027.3.1", "V2027.3.1",
		"v2027.3.1-rc", "v2027.3.1-rc.0", "v2027.3.1-rc.01", "v2027.3.1-RC.1", "v2027.3.1-beta.1",
		"v2027.3.1-rc.1-rc.1", "v2027.3.1.1", "v2027.3.1 ", " v2027.3.1", "v2027.3.1\n", "v2027x3.1",
	} {
		if v, ok := version.Parse(name); ok {
			t.Errorf("Parse(%q) = %q; want no version", name, v.String())
		}
	}
}

func highestFirst(names []string, a version.Accepts) []string {
	var out []string
	for _, v := range version.Descending(names, a) {
		out = append(out, v.String())
	}
	return out
}

// Each case is given in the order written and in the reverse order.
func TestDescendingExamples(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		accepts version.Accepts
		names   []string
		want    []string
	}{
		{"others passed over", version.Candidates, []string{commit, "latest", "v2027.3", "v2026.12.7", "v9999.99.99"}, []string{"v2026.12.7"}},
		{"year, month and count as numbers", version.Candidates,
			[]string{"v2027.3.9", "v2027.10.1", "v2027.3.10", "v2028.1.1", "v2027.4.1"},
			[]string{"v2028.1.1", "v2027.10.1", "v2027.4.1", "v2027.3.10", "v2027.3.9"}},
		{"a full version above its candidates", version.Candidates,
			[]string{"v2027.3.1-rc.9", "v2027.3.1", "v2027.3.2-rc.1", "v2027.3.1-rc.10"},
			[]string{"v2027.3.2-rc.1", "v2027.3.1", "v2027.3.1-rc.10", "v2027.3.1-rc.9"}},
		{"releases", version.Releases, []string{"v2027.3.1-rc.5", "v2027.3.2-rc.1", "v2027.3.1", "v2027.2.4"}, []string{"v2027.3.1", "v2027.2.4"}},
		{"releases with only candidates", version.Releases, []string{"v2027.3.1-rc.1", "v2027.3.2-rc.2"}, nil},
		{"no names", version.Candidates, nil, nil},
	} {
		reversed := slices.Clone(c.names)
		slices.Reverse(reversed)
		for _, names := range [][]string{c.names, reversed} {
			if got := highestFirst(names, c.accepts); !slices.Equal(got, c.want) {
				t.Errorf("%s: Descending(%q) = %q; want %q", c.name, names, got, c.want)
			}
		}
	}
}

// parts are a version's numbers as text; rc is empty for a full version.
type parts struct{ year, month, count, rc string }

func (p parts) String() string {
	s := "v" + p.year + "." + p.month + "." + p.count
	if p.rc != "" {
		s += "-rc." + p.rc
	}
	return s
}

func number(s string) *big.Int {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic(s)
	}
	return n
}

// order is the specified order: year, month and count as numbers, then a full
// version above its candidates, and candidates by number.
func order(a, b parts) int {
	full := func(p parts) int {
		if p.rc == "" {
			return 1
		}
		return 0
	}
	c := cmp.Or(number(a.year).Cmp(number(b.year)), number(a.month).Cmp(number(b.month)),
		number(a.count).Cmp(number(b.count)), cmp.Compare(full(a), full(b)))
	if c != 0 || a.rc == "" {
		return c
	}
	return number(a.rc).Cmp(number(b.rc))
}

// Small values collide, so that every part decides some comparison; long ones
// are past any machine integer.
var genParts = rapid.Custom(func(rt *rapid.T) parts {
	count := rapid.OneOf(rapid.SampledFrom([]string{"1", "2", "9", "10", "100"}), rapid.StringMatching(`[1-9][0-9]{0,30}`))
	p := parts{
		year:  rapid.OneOf(rapid.SampledFrom([]string{"2026", "2027"}), rapid.StringMatching(`[1-9][0-9]{3}`)).Draw(rt, "year"),
		month: rapid.SampledFrom([]string{"1", "2", "9", "10", "11", "12"}).Draw(rt, "month"),
		count: count.Draw(rt, "count"),
	}
	if rapid.Bool().Draw(rt, "candidate") {
		p.rc = count.Draw(rt, "rc")
	}
	return p
})

func TestOrderProperty(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		all := rapid.SliceOfNDistinct(genParts, 0, 12, parts.String).Draw(rt, "versions")
		junk := rapid.SliceOfN(rapid.SampledFrom([]string{"latest", commit, "v2027.3", "v9999.13.1", ""}), 0, 4).Draw(rt, "junk")
		var names []string
		for _, p := range all {
			names = append(names, p.String())
		}
		names = rapid.Permutation(append(names, junk...)).Draw(rt, "names")

		slices.SortFunc(all, func(a, b parts) int { return order(b, a) })
		for _, accepts := range []version.Accepts{version.Candidates, version.Releases} {
			var want []string
			for _, p := range all {
				if accepts == version.Candidates || p.rc == "" {
					want = append(want, p.String())
				}
			}
			if got := highestFirst(names, accepts); !slices.Equal(got, want) {
				rt.Fatalf("%s of %q = %q; want %q", accepts, names, got, want)
			}
		}

		a, b := genParts.Draw(rt, "a"), genParts.Draw(rt, "b")
		va, okA := version.Parse(a.String())
		vb, okB := version.Parse(b.String())
		if !okA || !okB {
			rt.Fatalf("Parse refused %q or %q", a, b)
		}
		if got, want := cmp.Compare(version.Compare(va, vb), 0), order(a, b); got != want {
			rt.Fatalf("Compare(%q, %q) has sign %d; want %d", a, b, got, want)
		}
	})
}
