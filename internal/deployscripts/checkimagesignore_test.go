package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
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

type ciCase struct{ name, body string }

// ciEach runs the check on each body. A faulty one must be named with each of
// names; a good one passes.
func ciEach(t *testing.T, passes bool, cases []ciCase, names ...string) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCITree(t)
			c.put(t, ciIgnore, tc.body)
			if passes {
				c.passes(t)
			} else {
				c.fails(t, append([]string{ciIgnore}, names...)...)
			}
			if t.Failed() {
				t.Logf("the file:\n%s", tc.body)
			}
		})
	}
}

func TestCheckImagesIgnoreFilePasses(t *testing.T) {
	t.Parallel()
	good := ciGood("CVE-2026-0001")
	ciEach(t, true, []ciCase{
		{"no entries", "vulnerabilities: []\n"},
		{"no entries, comments and blank lines", "# A comment.\n\n  # indented\nvulnerabilities: []\n\n# after\n"},
		{"one entry", ciFile(good)},
		{"two entries", ciFile(good, ciGood("CVE-2026-100002"))},
		{"comments and blank lines among the entries", "# A comment.\n\nvulnerabilities:\n\n  # of the entry\n" +
			strings.Replace(good.String(), "    purls:\n", "\n    # why this one\n    purls:\n", 1) + "\n"},
		{"two files", ciWith(func(e *ciEntry) {
			e.paths = []string{"usr/local/libexec/docker/cli-plugins/docker-compose", "bin/other_1.2+x"}
		})},
		{"two packages", ciWith(func(e *ciEntry) {
			e.purls = append(e.purls, "pkg:apk/alpine/busybox@1.37.0-r1")
		})},
	})
}

func TestCheckImagesIgnoreEntryLacks(t *testing.T) {
	t.Parallel()
	change := func(name string, f func(*ciEntry)) ciCase { return ciCase{name, ciWith(f)} }
	lines := func(name, old, to string) ciCase {
		return ciCase{name, strings.Replace(ciFile(ciGood("CVE-2026-0001")), old, to, 1)}
	}
	const path, purl = "      - usr/local/bin/program\n", "      - pkg:golang/stdlib@v1.24.6\n"
	date := "    expired_at: " + ciDay(10) + "\n"
	cases := []ciCase{
		change("no paths", func(e *ciEntry) { e.paths = nil }),
		lines("paths with none", path, ""),
		lines("an empty list of paths", "    paths:\n"+path, "    paths: []\n"),
		change("no purls", func(e *ciEntry) { e.purls = nil }),
		lines("purls with none", purl, ""),
		lines("an empty list of purls", "    purls:\n"+purl, "    purls: []\n"),
		change("a purl with no version", func(e *ciEntry) { e.purls = []string{"pkg:golang/stdlib"} }),
		change("a purl with an empty version", func(e *ciEntry) { e.purls = []string{"pkg:golang/stdlib@"} }),
		change("no statement", func(e *ciEntry) { e.statement = "" }),
		lines("a statement key with nothing", "statement: Why nothing is done.", "statement:"),
		lines("a statement of spaces", "statement: Why nothing is done.", "statement:    "),
		change("no date", func(e *ciEntry) { e.expires = "" }),
		lines("a date key with nothing", date, "    expired_at:\n"),
		change("a date in words", func(e *ciEntry) { e.expires = "never" }),
		change("a relative date", func(e *ciEntry) { e.expires = "tomorrow" }),
		change("words after the date", func(e *ciEntry) { e.expires = ciDay(10) + " tomorrow" }),
		change("a date with slashes", func(e *ciEntry) { e.expires = strings.ReplaceAll(ciDay(10), "-", "/") }),
		change("a date without dashes", func(e *ciEntry) { e.expires = strings.ReplaceAll(ciDay(10), "-", "") }),
		change("a date with a short year", func(e *ciEntry) { e.expires = ciDay(10)[2:] }),
		change("a date with a time", func(e *ciEntry) { e.expires = ciDay(10) + "T00:00:00Z" }),
		change("a month of one digit", func(e *ciEntry) { e.expires = "2026-1-05" }),
	}
	ciEach(t, false, cases, "CVE-2026-0001")
}

// Values that YAML reads as empty, or that make the file one it cannot read.
func TestCheckImagesIgnoreStatementNotPlainText(t *testing.T) {
	t.Parallel()
	var cases []ciCase
	for name, value := range map[string]string{
		"double quotes": `""`, "single quotes": `''`, "a comment alone": "# later",
		"a tilde": "~", "null": "null", "a block": "|", "a folded block": ">",
		"a colon within": "Compose 5.8.1: no fix yet", "a colon at the end": "No fix yet:",
		"a comment after it": "No fix yet # later", "a list": "[none]", "an alias": "*why",
	} {
		cases = append(cases, ciCase{name, ciWith(func(e *ciEntry) { e.statement = value })})
	}
	ciEach(t, false, cases, "CVE-2026-0001")
}

// An entry whose id is no CVE id has none to be named by.
func TestCheckImagesIgnoreEntryWithoutACVE(t *testing.T) {
	t.Parallel()
	var cases []ciCase
	for name, id := range map[string]string{
		"another kind of id": "GHSA-abcd-efgh-ijkl",
		"an empty id":        "",
		"no number":          "CVE-2026-",
		"two ids":            "CVE-2026-0001 CVE-2026-0002",
	} {
		cases = append(cases, ciCase{name, ciWith(func(e *ciEntry) { e.id = id })})
	}
	good := ciGood("CVE-2026-0001").String()
	cases = append(cases, ciCase{"an entry that does not begin with an id", "vulnerabilities:\n" +
		strings.Replace(good, "  - id: CVE-2026-0001\n    paths:", "  - paths:", 1)})
	ciEach(t, false, cases)
}

func TestCheckImagesIgnorePath(t *testing.T) {
	t.Parallel()
	var cases []ciCase
	for name, path := range map[string]string{
		"a leading slash":          "/usr/local/bin/program",
		"a star":                   "usr/local/bin/*",
		"a star within a name":     "usr/local/bin/pro*",
		"two stars":                "**/program",
		"two stars at the end":     "usr/**",
		"a question mark":          "usr/local/bin/progra?",
		"a star alone":             `"*"`,
		"nothing":                  "",
		"an empty string":          `""`,
		"an empty string, singly":  `''`,
		"a folder":                 "usr/local/bin/",
		"a pattern after a space":  "usr/local/bin/program usr/**",
		"a wildcard after a space": "usr/local/bin/program *",
	} {
		cases = append(cases,
			ciCase{name, ciWith(func(e *ciEntry) { e.paths = []string{path} })},
			ciCase{name + ", after a good one", ciWith(func(e *ciEntry) { e.paths = append(e.paths, path) })})
	}
	ciEach(t, false, cases, "CVE-2026-0001")
}

// The furthest date allowed is 30 days after today in UTC, whatever the
// machine's time zone. A date today or past is no fault.
func TestCheckImagesIgnoreDates(t *testing.T) {
	t.Parallel()
	// One of the two zones is on another day than UTC at any hour.
	for _, zone := range []string{"UTC0", "XXX-14", "XXX+12"} {
		for _, tc := range []struct {
			days   int
			passes bool
		}{
			{-4000, true}, {-31, true}, {-1, true}, {0, true}, {1, true}, {29, true}, {30, true},
			{31, false}, {32, false}, {90, false}, {4000, false},
		} {
			t.Run(fmt.Sprintf("%s %d days", zone, tc.days), func(t *testing.T) {
				t.Parallel()
				c := newCITree(t)
				var res result
				// Run again if the day turned between writing and checking.
				for today := ""; today != ciDay(0); {
					today = ciDay(0)
					c.put(t, ciIgnore, ciWith(func(e *ciEntry) { e.expires = ciDay(tc.days) }))
					env := baseEnv(c.root, "PATH="+c.bin+":"+os.Getenv("PATH"), "TZ="+zone)
					res = run(c.root, env, "", filepath.Join(c.root, "scripts", "check-images"))
				}
				want := 0
				if !tc.passes {
					want = 1
				}
				wantExit(t, res, want)
				if !tc.passes {
					for _, name := range []string{ciIgnore, "CVE-2026-0001"} {
						if !strings.Contains(output(res), name) {
							t.Errorf("output %q does not name %q", output(res), name)
						}
					}
				}
			})
		}
	}
}

// A date in the right shape that no calendar holds fails, past or to come.
func TestCheckImagesIgnoreImpossibleDate(t *testing.T) {
	t.Parallel()
	var cases []ciCase
	for _, day := range []string{"2026-13-45", "2026-02-30", "2025-02-29", "2026-00-10", "2026-01-00", "0000-99-99"} {
		cases = append(cases, ciCase{day, ciWith(func(e *ciEntry) { e.expires = day })})
	}
	ciEach(t, false, cases, "CVE-2026-0001")
}

func TestCheckImagesIgnoreOutsideTheLayout(t *testing.T) {
	t.Parallel()
	entry := ciGood("CVE-2026-0001").String()
	file := "vulnerabilities:\n" + entry
	ciEach(t, false, []ciCase{
		{"an entry on one line", "vulnerabilities: [{id: CVE-2026-0001}]\n"},
		{"an entry on one line of the list", "vulnerabilities:\n  - {id: CVE-2026-0001}\n"},
		{"a whole entry on one line after a good one", file + "  - {id: CVE-2026-0002}\n"},
		{"a list on one line", strings.Replace(file, "    paths:\n      - usr/local/bin/program\n",
			"    paths: [usr/local/bin/program]\n", 1)},
		{"a key the layout lacks", file + "    severity: HIGH\n"},
		{"another list of findings", file + "misconfigurations:\n"},
		{"a line of words", file + "and so on\n"},
		{"a statement over two lines", file + "      and more of it.\n"},
		{"an entry indented further", "vulnerabilities:\n" + "  " + strings.ReplaceAll(entry, "\n    ", "\n      ")},
		{"no vulnerabilities key", entry},
		{"entries after an empty list", "vulnerabilities: []\n" + entry},
		{"the key twice", file + "vulnerabilities:\n"},
		{"paths twice", file + "    paths:\n      - usr/local/bin/other\n"},
		{"purls twice", file + "    purls:\n      - pkg:golang/stdlib@v1.24.7\n"},
		{"the date twice", file + "    expired_at: " + ciDay(5) + "\n"},
		{"the statement twice", file + "    statement: Another.\n"},
		{"an empty file", ""},
		{"comments alone", "# A comment.\n"},
		{"the key with nothing under it", "vulnerabilities:\n"},
	})
}

func TestCheckImagesIgnoreFileMissing(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	if err := os.Remove(filepath.Join(c.root, ciIgnore)); err != nil {
		t.Fatal(err)
	}
	c.fails(t, ciIgnore)
}

// For any entries, the file passes only when every entry has all it must, and
// each faulty one is named.
func TestCheckImagesAnyIgnoreEntries(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	rapid.Check(t, func(rt *rapid.T) {
		var entries []ciEntry
		var faulty []string
		today := ciDay(0)
		for i := range rapid.IntRange(1, 4).Draw(rt, "entries") {
			e := ciGood(fmt.Sprintf("CVE-2026-%d", 1000+i))
			days := rapid.SampledFrom([]int{-400, -1, 0, 1, 29, 30, 31, 32, 365}).Draw(rt, "days")
			e.expires = ciDay(days)
			e.paths = rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,5}(/[a-z0-9_.-]{0,4}[a-z]){0,3}`),
				1, 3, rapid.ID[string]).Draw(rt, "paths")
			e.purls = rapid.SliceOfN(rapid.StringMatching(`pkg:golang/[a-z]{1,6}@v[0-9]\.[0-9]{1,2}\.[0-9]`),
				1, 3).Draw(rt, "purls")
			broken := rapid.SampledFrom([]string{"", "", "", "paths", "purls", "version", "statement", "date", "slash", "pattern"}).Draw(rt, "broken")
			switch broken {
			case "paths":
				e.paths = nil
			case "purls":
				e.purls = nil
			case "version":
				e.purls = []string{"pkg:golang/stdlib"}
			case "statement":
				e.statement = ""
			case "date":
				e.expires = ""
			case "slash":
				e.paths = []string{"/" + e.paths[0]}
			case "pattern":
				e.paths = []string{e.paths[0] + rapid.SampledFrom([]string{"*", "?", "/**"}).Draw(rt, "wildcard")}
			}
			if broken != "" || days > 30 {
				faulty = append(faulty, e.id)
			}
			entries = append(entries, e)
		}
		body := ciFile(entries...)
		c.put(t, ciIgnore, body)
		res := c.check()
		if ciDay(0) != today {
			return // the day turned, and with it what 30 days reaches
		}
		want := 0
		if len(faulty) > 0 {
			want = 1
		}
		if res.code != want {
			rt.Fatalf("exit %d, want %d for\n%s\noutput %q", res.code, want, body, output(res))
		}
		for _, id := range faulty {
			if !strings.Contains(output(res), id) {
				rt.Fatalf("output %q does not name %s of\n%s", output(res), id, body)
			}
		}
	})
}
