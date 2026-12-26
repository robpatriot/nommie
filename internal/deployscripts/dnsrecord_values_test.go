package deployscripts_test

import (
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// These tests are of the rules for SITE_DNS_RECORD, SITE_DNS_ZONE and
// SITE_HOST's place in the zone in deploy/scripts/values set.

const (
	recordName = "SITE_DNS_RECORD"
	zoneName   = "SITE_DNS_ZONE"
	labelName  = "SITE_DNS_LABEL"
	hostName   = "SITE_HOST"
)

// withDNS returns the example with the record and zone lines replaced, and
// SITE_HOST too unless host is empty. A record or zone of "-" leaves its line
// out.
func withDNS(example, record, zone, host string) string {
	for name, value := range map[string]string{recordName: record, zoneName: zone} {
		line := name + "=" + value
		if value == "-" {
			line = ""
		}
		example = withLine(example, name, line)
	}
	if host != "" {
		example = withLine(example, hostName, hostName+"="+host)
	}
	return example
}

// inZone is a site name inside the zone.
func inZone(zone string) string { return "nommie." + zone }

// faultLines lists the faults a refused set printed, one to a line.
func faultLines(stderr string) []string {
	var out []string
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "  ") {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return out
}

// wantSetRefused checks that set refused content, naming each of names, and
// kept what was stored: nothing, or the example.
func wantSetRefused(t *testing.T, content string, names ...string) {
	t.Helper()
	example := readExample(t)
	for _, previous := range []string{"", example} {
		st := newStage(t)
		if previous != "" {
			st.eng.addConfig(valuesConfig("check"), previous)
		}
		res := st.set("check", content)
		if res.code != 1 {
			t.Errorf("exit %d, stderr %q; want 1, for %q", res.code, res.stderr, content)
		}
		for _, n := range names {
			if !strings.Contains(res.stderr, n) {
				t.Errorf("stderr %q does not name %s", res.stderr, n)
			}
		}
		stored, held := st.eng.config(valuesConfig("check"))
		if held != (previous != "") || stored != previous {
			t.Errorf("after the refusal the stored values are %q (held %v); want %q", stored, held, previous)
		}
		st.wantNoLock(t, "check")
	}
}

// wantSetAccepted checks that set stored content and show prints it back.
func wantSetAccepted(t *testing.T, content string) {
	t.Helper()
	st := newStage(t)
	if res := st.set("check", content); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0, for %q", res.code, res.stderr, content)
	}
	if res := st.show("check"); res.stdout != content {
		t.Errorf("show printed %q; want %q", res.stdout, content)
	}
}

// Criterion 1: the example lists SITE_DNS_RECORD, with the word dynamic, and
// a file that lacks it is refused.
func TestDNSRecordIsInTheExampleAndRequired(t *testing.T) {
	t.Parallel()
	if !slices.Contains(exampleVariables(t), recordName) {
		t.Fatalf("the example lists %v; want %s among them", exampleVariables(t), recordName)
	}
	if got := exampleValues(t)[recordName]; got != "dynamic" {
		t.Errorf("the example gives %s as %q; want dynamic", recordName, got)
	}
	wantSetRefused(t, withLine(readExample(t), recordName, ""), recordName)
}

// Criterion 2: any other word is refused, naming the variable and the two
// words.
func TestDNSRecordOtherWordsAreRefused(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, word := range []string{"auto", "Dynamic", "MANUAL", "dynamic manual", "dynamic ", "manual,dynamic", "off", "on", "static", "1", "dyn"} {
		t.Run(word, func(t *testing.T) {
			wantSetRefused(t, withLine(example, recordName, recordName+"="+word), recordName, "dynamic", "manual")
		})
	}
}

// Criterion 2 as a property: anything but the two words is refused, naming
// the variable.
func TestDNSRecordAnythingButTheWordsIsRefused(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	st := newStage(t)
	rapid.Check(t, func(rt *rapid.T) {
		word := rapid.StringMatching(`[a-zA-Z0-9,._-][a-zA-Z0-9,._ -]{0,11}`).Filter(func(s string) bool {
			return s != "dynamic" && s != "manual"
		}).Draw(rt, "value")
		st.eng.fresh()
		res := st.set("check", withLine(example, recordName, recordName+"="+word))
		if res.code != 1 || !strings.Contains(res.stderr, recordName) {
			rt.Fatalf("%s=%q: exit %d, stderr %q; want 1 naming the variable", recordName, word, res.code, res.stderr)
		}
		if _, held := st.eng.config(valuesConfig("check")); held {
			rt.Fatalf("%s=%q: something was stored", recordName, word)
		}
	})
}

// Criteria 3 and 4: the zone may be empty only with manual.
func TestDNSZoneMayBeEmptyOnlyWithManual(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	cases := []struct {
		name, record, zone string
		want               []string // refused, naming these; nil: accepted
	}{
		{"dynamic, zone written", "dynamic", "example.com", nil},
		{"dynamic, zone empty", "dynamic", "", []string{zoneName}},
		{"manual, zone written", "manual", "example.com", nil},
		{"manual, zone empty", "manual", "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			content := withDNS(example, c.record, c.zone, "")
			if c.want == nil {
				wantSetAccepted(t, content)
				return
			}
			wantSetRefused(t, content, c.want...)
		})
	}
}

// Criterion 4: the zone line must still be written, and where in the file the
// record is makes no difference.
func TestDNSZoneLineMustBeWritten(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, record := range []string{"dynamic", "manual"} {
		t.Run(record+", zone line missing", func(t *testing.T) {
			wantSetRefused(t, withDNS(example, record, "-", ""), zoneName)
		})
	}
	// The record's line last, after the empty zone.
	last := func(record, zone string) string {
		return strings.TrimRight(withDNS(example, "-", zone, ""), "\n") + "\n" + recordName + "=" + record + "\n"
	}
	t.Run("manual written last, with the zone empty", func(t *testing.T) {
		wantSetAccepted(t, last("manual", ""))
	})
	t.Run("dynamic written last, with the zone empty", func(t *testing.T) {
		wantSetRefused(t, last("dynamic", ""), zoneName)
	})
}

// Criterion 4: the example lists no SITE_DNS_LABEL, so a file that names it is
// refused, as for any variable the example does not list.
func TestDNSLabelIsNoVariable(t *testing.T) {
	t.Parallel()
	if slices.Contains(exampleVariables(t), labelName) {
		t.Fatalf("the example lists %s", labelName)
	}
	example := readExample(t)
	for _, record := range recordsOfRules {
		for _, label := range []string{"nommie", "", "@"} {
			t.Run(record+" with label "+label, func(t *testing.T) {
				t.Parallel()
				wantSetRefused(t, withDNS(example, record, "example.com", "")+labelName+"="+label+"\n", labelName)
			})
		}
	}
}

// Criterion 4: when the record is missing, empty or neither word, its own
// fault alone is reported for it, and an empty zone is not a further fault.
func TestDNSRecordFaultIsReportedAlone(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for name, record := range map[string]string{"missing": "-", "empty": "", "neither word": "auto"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			res := st.set("check", withDNS(example, record, "", ""))
			if res.code != 1 {
				t.Fatalf("exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			faults := faultLines(res.stderr)
			if len(faults) != 1 || !strings.Contains(faults[0], recordName) {
				t.Errorf("faults %q; want the record's alone", faults)
			}
			if strings.Contains(res.stderr, zoneName) {
				t.Errorf("stderr %q names %s; want the record's fault alone", res.stderr, zoneName)
			}
		})
	}
	t.Run("a zone that is not a name is still a fault", func(t *testing.T) {
		t.Parallel()
		st := newStage(t)
		res := st.set("check", withDNS(example, "auto", "a", ""))
		for _, n := range []string{recordName, zoneName} {
			if !strings.Contains(res.stderr, n) {
				t.Errorf("stderr %q does not name %s", res.stderr, n)
			}
		}
	})
}

// longPart is the longest part a name may have, 63 characters, and tooLong is
// one character more.
var (
	longPart = strings.Repeat("a", 63)
	tooLong  = strings.Repeat("a", 64)
)

var (
	validZones     = []string{"example.com", "my-site.co.uk", "a.b", "A1.Example.COM", "a-b-c.d-e", longPart + ".com", "x." + longPart, "1.2", "a.b.c.d.e.f"}
	invalidZones   = []string{"example", "example.com.", "-a.com", "a..com", "a com", "a}.com", "a;b.com", "a-.com", "a.-b.com", ".com", "a.com ", "ex_ample.com", "@", "@.com", "a.com/x", tooLong + ".com", "a." + tooLong, "a.b$c", "a,b.com", "a{b}.com", "a#b.com", "a.-"}
	recordsOfRules = []string{"dynamic", "manual"}
)

// Criterion 5: a zone that is a DNS name passes, and any other is refused,
// whatever SITE_DNS_RECORD is.
func TestDNSZoneIsADNSName(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, record := range recordsOfRules {
		for _, zone := range validZones {
			t.Run(record+" accepts "+zone, func(t *testing.T) {
				t.Parallel()
				wantSetAccepted(t, withDNS(example, record, zone, inZone(zone)))
			})
		}
		for _, zone := range invalidZones {
			t.Run(record+" refuses "+zone, func(t *testing.T) {
				t.Parallel()
				wantSetRefused(t, withDNS(example, record, zone, ""), zoneName)
			})
		}
	}
}

// Criterion 6: SITE_HOST must be the zone or a name inside it, whatever
// SITE_DNS_RECORD is. A host that is no DNS name gets that fault alone.
func TestDNSHostLiesInTheZone(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	valid := []string{
		"nommie.example.com", "example.com", "play.nommie.example.com", "a-b.example.com", "1.example.com",
		"NOMMIE.example.com", longPart + ".example.com", longPart + "." + longPart + ".example.com", "a.b.c.d.example.com",
	}
	outside := []string{
		"nommie.example.org", "notexample.com", "nommie.example.comx", "xexample.com", "nommie.example",
		"example.org", "com", "nommie.EXAMPLE.com", "nommie.Example.com", "nommie.example.com.example.org",
		"nommie-example.com",
	}
	notNames := []string{
		"a b.example.com", ".example.com", "a..example.com", "example.com.", "nommie.example.com.",
		"a_b.example.com", "a}.example.com", "a;b.example.com", "-a.example.com", "a-.example.com",
		tooLong + ".example.com", "a.-.example.com", "nommie example.com", "https://nommie.example.com",
		"nommie.example.com/x", "*.example.com", "@.example.com", "$(x).example.com",
	}
	for _, record := range recordsOfRules {
		for _, host := range valid {
			t.Run(record+" accepts "+host, func(t *testing.T) {
				t.Parallel()
				wantSetAccepted(t, withDNS(example, record, "example.com", host))
			})
		}
		for _, host := range outside {
			t.Run(record+" refuses "+host, func(t *testing.T) {
				t.Parallel()
				wantSetRefused(t, withDNS(example, record, "example.com", host), hostName, zoneName)
			})
		}
		for _, host := range notNames {
			t.Run(record+" refuses the non-name "+host, func(t *testing.T) {
				t.Parallel()
				st := newStage(t)
				res := st.set("check", withDNS(example, record, "example.com", host))
				faults := faultLines(res.stderr)
				if res.code != 1 || len(faults) != 1 || !strings.HasSuffix(faults[0], ": "+notADNSName(host)) {
					t.Errorf("exit %d, faults %q; want 1 and that the host is no DNS name alone", res.code, faults)
				}
			})
		}
	}
}

// Criterion 6: the zone is the one the comparison uses, so a host that is in
// another zone is refused, and a deeper zone works as well.
func TestDNSHostIsComparedWithTheZoneGiven(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	cases := []struct {
		zone, host string
		accepted   bool
	}{
		{"my-site.co.uk", "my-site.co.uk", true},
		{"my-site.co.uk", "nommie.my-site.co.uk", true},
		{"my-site.co.uk", "play.nommie.my-site.co.uk", true},
		{"my-site.co.uk", "nommie.co.uk", false},
		{"my-site.co.uk", "co.uk", false},
		{"nommie.example.com", "nommie.example.com", true},
		{"nommie.example.com", "play.nommie.example.com", true},
		{"nommie.example.com", "example.com", false},
		{"nommie.example.com", "other.example.com", false},
		{"a.b", "x.a.b", true},
		{"a.b", "x.a.c", false},
	}
	for _, c := range cases {
		t.Run(c.zone+" and "+c.host, func(t *testing.T) {
			t.Parallel()
			content := withDNS(example, "dynamic", c.zone, c.host)
			if c.accepted {
				wantSetAccepted(t, content)
				return
			}
			wantSetRefused(t, content, hostName, zoneName)
		})
	}
}

// Criterion 6: with a zone empty or faulty, a DNS name is not looked for in
// it.
func TestDNSHostIsNotComparedWithoutAGoodZone(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	hosts := []string{"nommie.example.org", "localhost"}
	for _, host := range hosts {
		t.Run("manual, zone empty, host "+host, func(t *testing.T) {
			t.Parallel()
			wantSetAccepted(t, withDNS(example, "manual", "", host))
		})
		for _, record := range recordsOfRules {
			for _, zone := range []string{"example", "a..com", "a b.com"} {
				t.Run(record+", zone "+zone+", host "+host, func(t *testing.T) {
					t.Parallel()
					st := newStage(t)
					res := st.set("check", withDNS(example, record, zone, host))
					if res.code != 1 {
						t.Fatalf("exit %d, stderr %q; want 1", res.code, res.stderr)
					}
					faults := faultLines(res.stderr)
					if len(faults) != 1 || !strings.Contains(faults[0], zoneName) {
						t.Errorf("faults %q; want the zone's alone", faults)
					}
				})
			}
		}
	}
	t.Run("dynamic, zone empty, host differs: the empty zone alone", func(t *testing.T) {
		t.Parallel()
		st := newStage(t)
		res := st.set("check", withDNS(example, "dynamic", "", "nommie.example.org"))
		faults := faultLines(res.stderr)
		if res.code != 1 || len(faults) != 1 || !strings.Contains(faults[0], zoneName) {
			t.Errorf("exit %d, faults %q; want 1 and the zone's alone", res.code, faults)
		}
	})
}

// Criteria 5 and 6 as a property: names made of the parts the rule allows are
// stored as written, the host being the zone or a name inside it.
func TestDNSNamesOfValidPartsAreAccepted(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	st := newStage(t)
	part := rapid.StringMatching(`[A-Za-z0-9]([A-Za-z0-9-]{0,10}[A-Za-z0-9])?`)
	rapid.Check(t, func(rt *rapid.T) {
		zone := strings.Join(rapid.SliceOfN(part, 2, 4).Draw(rt, "zone parts"), ".")
		host := zone
		if rapid.Bool().Draw(rt, "a name inside the zone") {
			host = strings.Join(rapid.SliceOfN(part, 1, 3).Draw(rt, "host parts"), ".") + "." + zone
		}
		record := rapid.SampledFrom(recordsOfRules).Draw(rt, "record")
		content := withDNS(example, record, zone, host)
		st.eng.fresh()
		if res := st.set("check", content); res.code != 0 {
			rt.Fatalf("zone %q, host %q: exit %d, stderr %q; want 0", zone, host, res.code, res.stderr)
		}
		if res := st.show("check"); res.stdout != content {
			rt.Fatalf("show printed %q; want %q", res.stdout, content)
		}
	})
}

// Criteria 5 and 6 as a property: a valid name with a character a DNS name
// never holds put inside it is refused, naming the variable it is in.
func TestDNSNamesWithAForeignCharacterAreRefused(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	st := newStage(t)
	part := rapid.StringMatching(`[a-z0-9]{2,8}`)
	foreign := []rune(" }{;$`/\\_!#*,:=()[]|&<>%^~+?")
	rapid.Check(t, func(rt *rapid.T) {
		parts := rapid.SliceOfN(part, 2, 3).Draw(rt, "parts")
		valid := strings.Join(parts, ".")
		at := rapid.IntRange(1, len(valid)).Draw(rt, "place")
		bad := valid[:at] + string(rapid.SampledFrom(foreign).Draw(rt, "character")) + valid[at:]
		zone, host := "example.com", bad+".example.com"
		names := []string{notADNSName(host)}
		if rapid.Bool().Draw(rt, "the zone") {
			zone, host = bad, ""
			names = []string{zoneName}
		}
		st.eng.fresh()
		res := st.set("check", withDNS(example, rapid.SampledFrom(recordsOfRules).Draw(rt, "record"), zone, host))
		if res.code != 1 {
			rt.Fatalf("zone %q, host %q: exit %d, stderr %q; want 1", zone, host, res.code, res.stderr)
		}
		for _, n := range names {
			if !strings.Contains(res.stderr, n) {
				rt.Fatalf("zone %q, host %q: stderr %q does not name %s", zone, host, res.stderr, n)
			}
		}
		if _, held := st.eng.config(valuesConfig("check")); held {
			rt.Fatalf("zone %q, host %q: something was stored", zone, host)
		}
	})
}

// Criterion 7: every fault of criteria 2 to 6 is reported together with any
// other fault, and nothing is stored.
func TestDNSFaultsAreReportedWithOthers(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	cases := []struct {
		name    string
		content string
		names   []string
	}{
		{"a record and a zone, with the host missing", withDNS(withLine(example, hostName, ""), "auto", "a", ""),
			[]string{hostName, recordName, zoneName}},
		{"an empty zone and another variable", withDNS(withLine(example, "SITE_CLIENT_ID", "SITE_CLIENT_ID="), "dynamic", "", ""),
			[]string{"SITE_CLIENT_ID", zoneName}},
		{"a zone that is no name, with an unknown variable", withDNS(example, "manual", "x.com;", "") + "NOT_IN_THE_EXAMPLE=1\n",
			[]string{"NOT_IN_THE_EXAMPLE", zoneName}},
		{"an empty zone with a bad word elsewhere", withLine(withDNS(example, "dynamic", "", ""), "SITE_DEPLOYS", "SITE_DEPLOYS=auto"),
			[]string{"SITE_DEPLOYS", zoneName}},
		{"a host outside the zone with a bad word elsewhere", withLine(withDNS(example, "manual", "example.com", "nommie.example.org"), "SITE_DEPLOYS", "SITE_DEPLOYS=auto"),
			[]string{"SITE_DEPLOYS", hostName, zoneName}},
		{"a host outside the zone with a bad record", withDNS(example, "auto", "example.com", "nommie.example.org"),
			[]string{recordName, hostName, zoneName}},
		{"a host outside the zone with an unknown variable", withDNS(example, "dynamic", "example.com", "nommie.example.org") + labelName + "=nommie\n",
			[]string{labelName, hostName, zoneName}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wantSetRefused(t, c.content, c.names...)
		})
	}
}
