package deployscripts_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The accepted findings of the image scan, as scripts/check-images checks them.

const ciIgnore = "deploy/trivyignore.yaml"

// ciDay is the date that many days after today in UTC.
func ciDay(days int) string {
	return time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02")
}

// ciEntry is an entry in the layout the ignore file's header shows. A nil list
// or an empty value leaves its key out.
type ciEntry struct {
	id           string
	paths, purls []string
	expires      string
	statement    string
}

// ciGood is an entry with nothing wrong.
func ciGood(id string) ciEntry {
	return ciEntry{
		id:        id,
		paths:     []string{"usr/local/bin/program"},
		purls:     []string{"pkg:golang/stdlib@v1.24.6"},
		expires:   ciDay(10),
		statement: "Why nothing is done.",
	}
}

func (e ciEntry) String() string {
	s := "  - id: " + e.id + "\n"
	for _, list := range []struct {
		key    string
		values []string
	}{{"paths", e.paths}, {"purls", e.purls}} {
		if list.values == nil {
			continue
		}
		s += "    " + list.key + ":\n"
		for _, v := range list.values {
			s += "      - " + v + "\n"
		}
	}
	if e.expires != "" {
		s += "    expired_at: " + e.expires + "\n"
	}
	if e.statement != "" {
		s += "    statement: " + e.statement + "\n"
	}
	return s
}

func ciFile(entries ...ciEntry) string {
	s := "vulnerabilities:\n"
	for _, e := range entries {
		s += e.String()
	}
	return s
}

// ciWith is a file of one good entry, changed.
func ciWith(change func(*ciEntry)) string {
	e := ciGood("CVE-2026-0001")
	change(&e)
	return ciFile(e)
}

// One file with nothing wrong, in which comments and blank lines are allowed.
func TestCheckImagesIgnoreFilePasses(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	first := strings.Replace(ciGood("CVE-2026-0001").String(), "    purls:\n", "\n    # why this one\n    purls:\n", 1)
	c.put(t, ciIgnore, "# A comment.\n\nvulnerabilities:\n\n  # of the entry\n"+first+ciGood("CVE-2026-100002").String())
	c.passes(t)
}

// Each rule of an entry, broken once. The fault names the file and the entry.
func TestCheckImagesIgnoreEntryFaults(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{"no paths", ciWith(func(e *ciEntry) { e.paths = nil })},
		{"a path with a leading slash", ciWith(func(e *ciEntry) { e.paths = []string{"/usr/local/bin/program"} })},
		{"a path with a star", ciWith(func(e *ciEntry) { e.paths = []string{"usr/local/bin/*"} })},
		{"no purls", ciWith(func(e *ciEntry) { e.purls = nil })},
		{"a purl with no version", ciWith(func(e *ciEntry) { e.purls = []string{"pkg:golang/stdlib"} })},
		{"no statement", ciWith(func(e *ciEntry) { e.statement = "" })},
		{"no date", ciWith(func(e *ciEntry) { e.expires = "" })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCITree(t)
			c.put(t, ciIgnore, tc.body)
			c.fails(t, ciIgnore, "CVE-2026-0001")
		})
	}
}

// A line the layout lacks is a fault of the file, named by its number.
func TestCheckImagesIgnoreKeyTheLayoutLacks(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	c.put(t, ciIgnore, ciFile(ciGood("CVE-2026-0001"))+"    severity: HIGH\n")
	c.fails(t, ciIgnore, "line 9", "severity")
}

// The furthest date allowed is 30 days after today in UTC.
func TestCheckImagesIgnoreDates(t *testing.T) {
	t.Parallel()
	for days, want := range map[int]int{30: 0, 31: 1} {
		t.Run(fmt.Sprintf("%d days", days), func(t *testing.T) {
			t.Parallel()
			c := newCITree(t)
			var res result
			// Run again if the day turned between writing and checking.
			for today := ""; today != ciDay(0); {
				today = ciDay(0)
				c.put(t, ciIgnore, ciWith(func(e *ciEntry) { e.expires = ciDay(days) }))
				res = c.check()
			}
			wantExit(t, res, want)
		})
	}
}
