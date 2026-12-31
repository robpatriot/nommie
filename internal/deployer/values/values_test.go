package values_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/deployer/values"
)

// good is a file of values with no fault, one variable to a line in the order
// of deploy/public.env.example, so that a line's number is its place here.
var good = []string{
	"SITE_HOST=nommie.example.com",
	"SITE_DNS_RECORD=dynamic",
	"SITE_DNS_ZONE=example.com",
	"SITE_CLIENT_ID=id.apps.googleusercontent.com",
	"SITE_ADMIN_EMAIL=admin@example.com",
	"SITE_ALLOWED_EMAILS=admin@example.com,player@example.com",
	"SITE_BACKENDS=1",
	"SITE_DEPLOYS=manual",
	"SITE_ACCEPTS=releases",
	"SITE_POLL_INTERVAL=3600",
}

func variables() []string {
	var out []string
	for _, line := range good {
		name, _, _ := strings.Cut(line, "=")
		out = append(out, name)
	}
	return out
}

// file is the good file with each edit made: "NAME=value" replaces that
// variable's line, and "-NAME" leaves it out.
func file(edits ...string) string {
	lines := slices.Clone(good)
	for _, edit := range edits {
		drop, dropped := strings.CutPrefix(edit, "-")
		name, _, _ := strings.Cut(edit, "=")
		if dropped {
			name = drop
		}
		at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, name+"=") })
		if at < 0 {
			panic("no line of " + name)
		}
		if dropped {
			lines = slices.Delete(lines, at, at+1)
		} else {
			lines[at] = edit
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestNames(t *testing.T) {
	t.Parallel()
	example := "# A comment, NOT=this\n\nSITE_B=1\n#SITE_C=2\nSITE_A=\n"
	if got, want := values.Names(example), []string{"SITE_B", "SITE_A"}; !slices.Equal(got, want) {
		t.Errorf("Names = %q; want %q", got, want)
	}
}

// fault is one fault's variable and its two texts.
type fault struct{ variable, reason, quoting string }

// plain is a fault that quotes nothing in either text.
func plain(variable, text string) fault {
	return fault{variable, variable + " " + text, variable + " " + text}
}

func quoting(variable, text, value string) fault {
	f := plain(variable, text)
	f.quoting += ", not " + value
	return f
}

const (
	isMissing = "is missing"
	isEmpty   = "is empty"
	aName     = "is a DNS name"
	aZone     = "is a DNS name of two parts or more"
	interval  = "is a whole number of seconds above 0, of at most nine digits"
	backends  = "is a whole number above 0"
)

func outside(zone, host string) fault {
	return fault{"SITE_HOST", "SITE_HOST is SITE_DNS_ZONE or a DNS name in it",
		"SITE_HOST is SITE_DNS_ZONE, " + zone + ", or a DNS name in it, not " + host}
}

// Every fault of stored values, and what is none.
func TestFaults(t *testing.T) {
	t.Parallel()
	type faultCase struct {
		name string
		text string
		want []fault
	}
	cases := []faultCase{
		{"the good file", file(), nil},
		{"emails empty", file("SITE_ALLOWED_EMAILS="), nil},
		{"the site is the zone", file("SITE_HOST=example.com"), nil},
		{"manual, no zone", file("SITE_DNS_RECORD=manual", "SITE_DNS_ZONE="), nil},
		{"the other words", file("SITE_DEPLOYS=poll", "SITE_ACCEPTS=candidates", "SITE_BACKENDS=12", "SITE_POLL_INTERVAL=1"), nil},
		{"unlisted variables ignored", file() + "OTHER=\nSITE_OTHER=\"x\"\n", nil},
		{"the last of two counts, good", "SITE_BACKENDS=none\n" + file(), nil},
		{"the last of two counts, bad", file() + "SITE_BACKENDS=none\n", []fault{quoting("SITE_BACKENDS", backends, "none")}},
		{"bad deploys", file("SITE_DEPLOYS=auto"), []fault{quoting("SITE_DEPLOYS", "is poll or manual", "auto")}},
		{"bad accepts", file("SITE_ACCEPTS=Releases"), []fault{quoting("SITE_ACCEPTS", "is candidates or releases", "Releases")}},
		{"bad record", file("SITE_DNS_RECORD=dynamic "), []fault{quoting("SITE_DNS_RECORD", "is dynamic or manual", "dynamic ")}},
		{"interval zero", file("SITE_POLL_INTERVAL=0"), []fault{quoting("SITE_POLL_INTERVAL", interval, "0")}},
		{"interval of ten digits", file("SITE_POLL_INTERVAL=1000000000"), []fault{quoting("SITE_POLL_INTERVAL", interval, "1000000000")}},
		{"interval with a unit", file("SITE_POLL_INTERVAL=1h"), []fault{quoting("SITE_POLL_INTERVAL", interval, "1h")}},
		{"backends with a leading zero", file("SITE_BACKENDS=01"), []fault{quoting("SITE_BACKENDS", backends, "01")}},
		{"host no name", file("SITE_HOST=a b"), []fault{quoting("SITE_HOST", aName, "a b")}},
		{"host no name, no zone", file("SITE_DNS_RECORD=manual", "SITE_DNS_ZONE=", "SITE_HOST=a_b"), []fault{quoting("SITE_HOST", aName, "a_b")}},
		{"zone of one part", file("SITE_DNS_ZONE=example"), []fault{quoting("SITE_DNS_ZONE", aZone, "example")}},
		{"zone and host no names", file("SITE_DNS_ZONE=a..com", "SITE_HOST=.x"),
			[]fault{quoting("SITE_HOST", aName, ".x"), quoting("SITE_DNS_ZONE", aZone, "a..com")}},
		{"host outside the zone", file("SITE_HOST=nommie.other.test"), []fault{outside("example.com", "nommie.other.test")}},
		{"host outside the zone, manual", file("SITE_DNS_RECORD=manual", "SITE_HOST=notexample.com"), []fault{outside("example.com", "notexample.com")}},
		{"zone empty, record bad", file("SITE_DNS_RECORD=auto", "SITE_DNS_ZONE="), []fault{quoting("SITE_DNS_RECORD", "is dynamic or manual", "auto")}},
		{"zone empty, record empty", file("SITE_DNS_RECORD=", "SITE_DNS_ZONE="), []fault{plain("SITE_DNS_RECORD", isEmpty)}},
		{"zone empty, record missing", file("-SITE_DNS_RECORD", "SITE_DNS_ZONE="), []fault{plain("SITE_DNS_RECORD", isMissing)}},
		{"several at once", file("-SITE_HOST", "SITE_CLIENT_ID=", "SITE_DEPLOYS=x"),
			[]fault{plain("SITE_HOST", isMissing), plain("SITE_CLIENT_ID", isEmpty), quoting("SITE_DEPLOYS", "is poll or manual", "x")}},
	}
	for _, name := range variables() {
		cases = append(cases, faultCase{name + " missing", file("-" + name), []fault{plain(name, isMissing)}})
		if name != "SITE_ALLOWED_EMAILS" {
			cases = append(cases, faultCase{name + " empty", file(name + "="), []fault{plain(name, isEmpty)}})
		}
	}
	for _, c := range cases {
		var got []fault
		for _, f := range values.Faults(values.Stored(c.text, variables()), variables()) {
			got = append(got, fault{f.Variable, f.Reason, f.Quoting})
		}
		order := func(a, b fault) int { return strings.Compare(a.reason, b.reason) }
		slices.SortFunc(got, order)
		slices.SortFunc(c.want, order)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: faults %q; want %q", c.name, got, c.want)
		}
	}
}

// The text that goes on to other logs, a label and the database holds no
// stored value, whatever is wrong.
func TestReasonNeverHoldsAValue(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		mark := "qzj" + rapid.StringMatching(`[a-z0-9]{6}`).Draw(rt, "mark")
		forms := []string{mark, mark + "@private.test", mark + ".test", "a." + mark + ".elsewhere.test", `"` + mark + `"`, mark + " x\r", "1" + mark}
		var text strings.Builder
		for _, line := range good {
			name, _, _ := strings.Cut(line, "=")
			switch rapid.SampledFrom([]string{"keep", "missing", "empty", "marked"}).Draw(rt, name) {
			case "keep":
				text.WriteString(line + "\n")
			case "empty":
				text.WriteString(name + "=\n")
			case "marked":
				text.WriteString(name + "=" + rapid.SampledFrom(forms).Draw(rt, name+" value") + "\n")
			}
		}
		for _, f := range values.Faults(values.Stored(text.String(), variables()), variables()) {
			if strings.Contains(f.Reason, mark) {
				rt.Fatalf("stored %q: reason %q holds a stored value", text.String(), f.Reason)
			}
		}
	})
}

// What set refuses, each fault with the number of its line where it has one.
func TestFileFaults(t *testing.T) {
	t.Parallel()
	form := func(n int) string {
		return fmt.Sprintf("line %d is not blank, a comment beginning #, or NAME=value with no spaces around the =", n)
	}
	quote := func(n int, name string) string {
		return fmt.Sprintf("line %d: the value of %s holds a quote or a carriage return", n, name)
	}
	var allMissing []string
	for _, name := range variables() {
		allMissing = append(allMissing, name+" is missing")
	}
	hostForm := []string{form(1), "SITE_HOST is missing"}
	for _, c := range []struct {
		name string
		text string
		want []string
	}{
		{"nothing at all", "", allMissing},
		{"a variable missing", file("-SITE_CLIENT_ID"), []string{"SITE_CLIENT_ID is missing"}},
		{"space before the name", strings.Replace(file(), "SITE_HOST", " SITE_HOST", 1), hostForm},
		{"space before the equals", strings.Replace(file(), "SITE_HOST=", "SITE_HOST =", 1), hostForm},
		{"space after the equals", strings.Replace(file(), "SITE_HOST=", "SITE_HOST= ", 1), hostForm},
		{"words", file() + "just some words\n", []string{form(11)}},
		{"a name alone, unended", file() + "SITE_HOST", []string{form(11)}},
		{"an indented comment", file() + "\n  # no\n", []string{form(12)}},
		{"not listed", file() + "OTHER=1\n", []string{"line 11: OTHER is not a variable of deploy/public.env.example"}},
		{"empty", file("SITE_CLIENT_ID="), []string{"line 4: SITE_CLIENT_ID is empty"}},
		{"empty host", file("SITE_HOST="), []string{"line 1: SITE_HOST is empty"}},
		{"empty word", file("SITE_DEPLOYS="), []string{"line 8: SITE_DEPLOYS is empty"}},
		{"empty zone, dynamic", file("SITE_DNS_ZONE="), []string{"line 3: SITE_DNS_ZONE is empty"}},
		{"double quote", file(`SITE_CLIENT_ID=a"b`), []string{quote(4, "SITE_CLIENT_ID")}},
		{"single quote", file(`SITE_ALLOWED_EMAILS='a@example.com'`), []string{quote(6, "SITE_ALLOWED_EMAILS")}},
		{"carriage return", file("SITE_ADMIN_EMAIL=a@example.com\r"), []string{quote(5, "SITE_ADMIN_EMAIL")}},
		{"quoted host", file(`SITE_HOST="nommie.example.com"`), []string{quote(1, "SITE_HOST")}},
		{"host with a carriage return", file("SITE_HOST=nommie.example.com\r"), []string{quote(1, "SITE_HOST")}},
		{"quoted zone", file(`SITE_DNS_ZONE='example.com'`), []string{quote(3, "SITE_DNS_ZONE")}},
		{"quoted word", file(`SITE_DEPLOYS="poll"`), []string{quote(8, "SITE_DEPLOYS"), `SITE_DEPLOYS is poll or manual, not "poll"`}},
		{"quoted number", file(`SITE_BACKENDS='2'`), []string{quote(7, "SITE_BACKENDS"), "SITE_BACKENDS is a whole number above 0, not '2'"}},
		{"bad interval", file("SITE_POLL_INTERVAL=0"), []string{"SITE_POLL_INTERVAL is a whole number of seconds above 0, of at most nine digits, not 0"}},
		{"host no name", file("SITE_HOST=a_b"), []string{"line 1: SITE_HOST is a DNS name, not a_b"}},
		{"zone of one part", file("SITE_DNS_ZONE=zone"), []string{"line 3: SITE_DNS_ZONE is a DNS name of two parts or more, not zone"}},
		{"host outside the zone", file("SITE_HOST=x.other.test"),
			[]string{"line 1: SITE_HOST is SITE_DNS_ZONE, example.com, or a DNS name in it, not x.other.test"}},
		// A line's form, emptiness and quotes are judged though a later one is
		// good; every other rule looks at the last alone.
		{"an empty line before a good one", "SITE_HOST=\n" + file(), []string{"line 1: SITE_HOST is empty"}},
		{"a quote before a good one", "SITE_CLIENT_ID='x'\n" + file(), []string{quote(1, "SITE_CLIENT_ID")}},
		{"a bad form before a good one", "SITE_HOST= x\n" + file(), []string{form(1)}},
		{"bad values before good ones", "SITE_DEPLOYS=x\nSITE_HOST=a_b\nSITE_DNS_ZONE=\n" + file(), nil},
		{"a bad word after a good one", file() + "SITE_DEPLOYS=x\n", []string{"SITE_DEPLOYS is poll or manual, not x"}},
		{"a bad host after a good one", file() + "SITE_HOST=a_b\n", []string{"line 11: SITE_HOST is a DNS name, not a_b"}},

		{"accepted as it is", file(), nil},
		{"blank lines and comments", "\n   \n# a comment\n#X = \"y\"\n" + file() + "\n", nil},
		{"no final newline", strings.TrimSuffix(file(), "\n"), nil},
		{"emails empty", file("SITE_ALLOWED_EMAILS="), nil},
		{"manual, no zone", file("SITE_DNS_RECORD=manual", "SITE_DNS_ZONE="), nil},
		{"taken literally", file("SITE_CLIENT_ID=a=b  $HOME `x` *; # c "), nil},
	} {
		got := values.FileFaults(c.text, variables())
		slices.Sort(got)
		want := slices.Clone(c.want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: faults %q; want %q", c.name, got, want)
		}
	}
}

// isName is the rule, written apart from the package's: parts separated by
// single dots, each 1 to 63 ASCII letters, digits or hyphens, beginning and
// ending with a letter or digit.
func isName(name string) bool {
	const alnum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for part := range strings.SplitSeq(name, ".") {
		if len(part) < 1 || len(part) > 63 || strings.Trim(part, alnum+"-") != "" ||
			part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
	}
	return true
}

// What counts as a DNS name, of the host and of the zone, which needs two
// parts.
func TestDNSNameProperty(t *testing.T) {
	t.Parallel()
	part := rapid.OneOf(
		rapid.StringMatching(`[A-Za-z0-9]([A-Za-z0-9-]{0,6}[A-Za-z0-9])?`),
		rapid.StringMatching(`[a-z0-9-]{0,4}`),
		rapid.StringMatching(`[a-z0-9]{62,65}`),
	)
	name := rapid.OneOf(
		rapid.Custom(func(rt *rapid.T) string {
			return strings.Join(rapid.SliceOfN(part, 1, 4).Draw(rt, "parts"), ".")
		}),
		rapid.StringMatching(`[a-z0-9._:/$(){}=*@;# é-]{1,12}`),
	).Filter(func(s string) bool { return s != "" })
	faulty := func(stored string, variable string) bool {
		return slices.ContainsFunc(values.Faults(values.Stored(stored, variables()), variables()),
			func(f values.Fault) bool { return f.Variable == variable })
	}
	rapid.Check(t, func(rt *rapid.T) {
		n := name.Draw(rt, "name")
		host := file("SITE_DNS_RECORD=manual", "SITE_DNS_ZONE=", "SITE_HOST="+n)
		if got := faulty(host, "SITE_HOST"); got == isName(n) {
			rt.Fatalf("host %q: a fault %v; a DNS name %v", n, got, isName(n))
		}
		zone := file("SITE_DNS_ZONE="+n, "SITE_HOST="+n)
		fits := isName(n) && strings.Contains(n, ".")
		if got := faulty(zone, "SITE_DNS_ZONE"); got == fits {
			rt.Fatalf("zone %q: a fault %v; a zone %v", n, got, fits)
		}
	})
}

func TestDNSLabel(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		host, zone, label string
		in                bool
	}{
		{"example.com", "example.com", "@", true},
		{"nommie.example.com", "example.com", "nommie", true},
		{"play.nommie.example.com", "example.com", "play.nommie", true},
		{"notexample.com", "example.com", "", false},
		{"example.org", "example.com", "", false},
		{"com", "example.com", "", false},
		{".example.com", "example.com", "", false},
		{"a..example.com", "example.com", "", false},
		{"nommie.Example.com", "example.com", "", false},
	} {
		label, in := values.DNSLabel(c.host, c.zone)
		if in != c.in || in && label != c.label {
			t.Errorf("DNSLabel(%q, %q) = %q, %v; want %q, %v", c.host, c.zone, label, in, c.label, c.in)
		}
	}
}
