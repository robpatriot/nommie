// Package version reads and orders the names of versions.
//
// A version is vYYYY.M.N, the Nth release of a month, or vYYYY.M.N-rc.N, a
// candidate for one: v2027.3.1, v2027.3.1-rc.2. A year has four digits, a
// month runs from 1 to 12 and the counts from 1, with no leading zeros.
package version

import (
	"cmp"
	"regexp"
	"slices"
)

var form = regexp.MustCompile(`^v([1-9][0-9]{3})\.([1-9]|1[0-2])\.([1-9][0-9]*)(?:-rc\.([1-9][0-9]*))?$`)

// Version is one version. Its numbers are kept as they are written, since a
// count may be of any length.
type Version struct {
	name                          string
	year, month, count, candidate string
}

// Parse reads a name, and reports whether it is a version's.
func Parse(name string) (Version, bool) {
	m := form.FindStringSubmatch(name)
	if m == nil {
		return Version{}, false
	}
	return Version{name: name, year: m[1], month: m[2], count: m[3], candidate: m[4]}, true
}

// String is the version's name.
func (v Version) String() string { return v.name }

// Full reports whether v is a full version and not a candidate for one.
func (v Version) Full() bool { return v.candidate == "" }

// Compare orders versions by year, month and count. A full version is above
// every candidate for it, and those are ordered by their number.
func Compare(a, b Version) int {
	return cmp.Or(
		compareNumbers(a.year, b.year),
		compareNumbers(a.month, b.month),
		compareNumbers(a.count, b.count),
		compareCandidates(a, b),
	)
}

func compareCandidates(a, b Version) int {
	switch {
	case a.Full() && b.Full():
		return 0
	case a.Full():
		return 1
	case b.Full():
		return -1
	}
	return compareNumbers(a.candidate, b.candidate)
}

// compareNumbers compares two whole numbers with no leading zeros, of any
// length: the longer is the greater.
func compareNumbers(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
}

// Accepts says which versions are taken: every one, or full ones alone.
type Accepts string

const (
	Candidates Accepts = "candidates"
	Releases   Accepts = "releases"
)

// Valid reports whether a is one of the two words.
func (a Accepts) Valid() bool { return a == Candidates || a == Releases }

// Descending gives the versions among names that a takes, the highest first.
// Names of any other form, such as commits or latest, are passed over.
func Descending(names []string, a Accepts) []Version {
	var out []Version
	for _, name := range names {
		if v, ok := Parse(name); ok && (v.Full() || a == Candidates) {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(x, y Version) int { return Compare(y, x) })
	return out
}
