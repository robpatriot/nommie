package deployscripts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// SITE_HOST is always a DNS name: deploy/scripts/values set and a deploy
// reading the stored values refuse any other, whatever SITE_DNS_ZONE and
// SITE_DNS_RECORD hold.

// isDNSName is the rule, written apart from the scripts' own: one part or more
// separated by single dots, each part 1 to 63 ASCII letters, digits or hyphens,
// beginning and ending with a letter or digit.
func isDNSName(name string) bool {
	alnum := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
	}
	for _, part := range strings.Split(name, ".") {
		if len(part) < 1 || len(part) > 63 || !alnum(part[0]) || !alnum(part[len(part)-1]) {
			return false
		}
		for i := range len(part) {
			if !alnum(part[i]) && part[i] != '-' {
				return false
			}
		}
	}
	return true
}

func notADNSName(host string) string { return "SITE_HOST is a DNS name, not " + host }

// inTheZoneFault is in the fault of a host that is not in the zone.
const inTheZoneFault = "or a DNS name in it"

// refusedHosts are values that are no DNS name.
var refusedHosts = []string{
	"not a name", "$(x)", "a=b", "a b.example.com", "example.com {", "a..b", "-a.example.com",
	"a-.example.com", ".example.com", "example.com.", "example.com:8443", "https://example.com",
	tooLong, tooLong + ".example.com", "example." + tooLong, "a_b.example.com", "*.example.com",
	"example.com ", "example.com\t", "a,b.example.com", "}", ".", "-",
}

// hostSettings are the ways SITE_DNS_RECORD and SITE_DNS_ZONE can stand beside
// a host, with the variables at fault in them apart from the host.
var hostSettings = []struct {
	record, zone string
	others       []string
}{
	{"manual", "", nil},
	{"manual", "example.com", nil},
	{"dynamic", "example.com", nil},
	{"dynamic", "", []string{zoneName}},
	{"manual", "a..com", []string{zoneName}},
	{"dynamic", "example", []string{zoneName}},
	{"auto", "example.com", []string{recordName}},
	{"auto", "", []string{recordName}},
	{"", "", []string{recordName}},
	{"-", "", []string{recordName}},
}

// lineOf is the number of the line of content that sets the variable.
func lineOf(t *testing.T, content, variable string) int {
	t.Helper()
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, variable+"=") {
			return i + 1
		}
	}
	t.Fatalf("no line sets %s in %q", variable, content)
	return 0
}

// wantHostAndOthers checks the faults set printed: the one given for the host,
// once, and one for each other variable, and no more.
func wantHostAndOthers(t *testing.T, stderr, hostFault string, others []string) {
	t.Helper()
	faults := faultLines(stderr)
	if len(faults) != 1+len(others) {
		t.Errorf("faults %q; want %d", faults, 1+len(others))
	}
	// faultLines trims each line, so a host ending in a space or a tab is
	// compared without it.
	hostFault = strings.TrimSpace(hostFault)
	if !slices.Contains(faults, hostFault) {
		t.Errorf("faults %q; want %q among them", faults, hostFault)
	}
	for _, name := range others {
		if !slices.ContainsFunc(faults, func(f string) bool { return f != hostFault && strings.Contains(f, name) }) {
			t.Errorf("faults %q; want one of %s", faults, name)
		}
	}
	if strings.Contains(stderr, inTheZoneFault) {
		t.Errorf("stderr %q also looks for the host in the zone", stderr)
	}
}

func TestValuesRefuseAHostThatIsNoDNSName(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, host := range refusedHosts {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			if isDNSName(host) {
				t.Fatalf("%q is a DNS name by the rule", host)
			}
			st := newStage(t)
			for _, s := range hostSettings {
				st.eng.fresh()
				content := withDNS(example, s.record, s.zone, host)
				res := st.set("check", content)
				if res.code != 1 {
					t.Errorf("record %q, zone %q: exit %d, stderr %q; want 1", s.record, s.zone, res.code, res.stderr)
					continue
				}
				want := fmt.Sprintf("line %d: %s", lineOf(t, content, hostName), notADNSName(host))
				wantHostAndOthers(t, res.stderr, want, s.others)
				if _, held := st.eng.config(valuesConfig("check")); held {
					t.Errorf("record %q, zone %q: something was stored", s.record, s.zone)
				}
			}
		})
	}
}

// With no zone, a DNS name of any zone is accepted, one of a single part too.
func TestValuesAcceptAnyDNSNameWithoutAZone(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, host := range []string{
		"localhost", "a", "1", "a-b", "a--b.org", longPart, longPart + "." + longPart,
		"a.b.c.d.e", "XN--abc.Example.COM", "nommie.example.org", "127.0.0.1",
	} {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			wantSetAccepted(t, withDNS(example, "manual", "", host))
		})
	}
}

// A host that is empty, or holds a quote or a carriage return, keeps the fault
// it has for that, and gets no second one for not being a DNS name.
func TestValuesGiveAnEmptyOrQuotedHostItsOwnFaultAlone(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for name, value := range map[string]string{
		"empty": "", "a double quote": `a"b`, "a single quote": "'x'", "a carriage return": "example.com\r",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			for _, s := range hostSettings {
				st.eng.fresh()
				content := withLine(withDNS(example, s.record, s.zone, ""), hostName, hostName+"="+value)
				res := st.set("check", content)
				faults := faultLines(res.stderr)
				var ofHost []string
				for _, f := range faults {
					if strings.Contains(f, hostName) {
						ofHost = append(ofHost, f)
					}
				}
				if res.code != 1 || len(ofHost) != 1 || len(faults) != 1+len(s.others) {
					t.Errorf("record %q, zone %q: exit %d, faults %q; want 1, one of the host and one of each of %v",
						s.record, s.zone, res.code, faults, s.others)
				}
				if strings.Contains(res.stderr, "SITE_HOST is a DNS name") {
					t.Errorf("record %q, zone %q: stderr %q; want the host's own fault alone", s.record, s.zone, res.stderr)
				}
				if strings.Contains(res.stderr, inTheZoneFault) {
					t.Errorf("record %q, zone %q: stderr %q looks for the host in the zone", s.record, s.zone, res.stderr)
				}
			}
		})
	}
}

// storeForDeploy stores these values as they are, unchecked, in an emptied
// swarm in which a deploy stops at the rendering of the stack if it gets that
// far.
func storeForDeploy(st *stage, content string) {
	st.eng.fresh()
	st.eng.addConfig(valuesConfig("check"), content)
	st.eng.set("DOCKER_FAIL", "stack:config")
}

func TestDeployRefusesAStoredHostThatIsNoDNSName(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, host := range refusedHosts {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			for _, s := range hostSettings {
				storeForDeploy(st, withDNS(example, s.record, s.zone, host))
				res := st.runWith([]string{"IMAGE_TAG=" + deployTag}, "", "deploy", "check")
				where := fmt.Sprintf("record %q, zone %q", s.record, s.zone)
				if res.code != 1 {
					t.Errorf("%s: exit %d, stderr %q; want 1", where, res.code, res.stderr)
				}
				if n := strings.Count(res.stderr, notADNSName(host)); n != 1 {
					t.Errorf("%s: stderr %q holds %q %d times; want once", where, res.stderr, notADNSName(host), n)
				}
				if strings.Contains(res.stderr, inTheZoneFault) {
					t.Errorf("%s: stderr %q also looks for the host in the zone", where, res.stderr)
				}
				for _, name := range []string{zoneName, recordName} {
					if named := strings.Contains(res.stderr, name); named != slices.Contains(s.others, name) {
						t.Errorf("%s: stderr %q names %s: %v; want %v", where, res.stderr, name, named, !named)
					}
				}
				if calls := st.eng.calls("stack"); len(calls) != 0 {
					t.Errorf("%s: a refused deploy ran %v", where, calls)
				}
				st.wantNoLock(t, "check")
			}
		})
	}
}

// A stored host with a quote or a carriage return is no DNS name either.
func TestDeployRefusesAStoredHostWithAQuoteOrCarriageReturn(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for name, host := range map[string]string{"a double quote": `a"b`, "a single quote": "a'b", "a carriage return": "example.com\r"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			storeForDeploy(st, withDNS(example, "manual", "", host))
			res := st.runWith([]string{"IMAGE_TAG=" + deployTag}, "", "deploy", "check")
			if res.code != 1 || !strings.Contains(res.stderr, hostName) {
				t.Errorf("exit %d, stderr %q; want 1 naming the host", res.code, res.stderr)
			}
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
		})
	}
}

func TestDeployNamesAnEmptyStoredHostAsEmptyAlone(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	st := newStage(t)
	for _, s := range hostSettings {
		storeForDeploy(st, withLine(withDNS(example, s.record, s.zone, ""), hostName, hostName+"="))
		res := st.runWith([]string{"IMAGE_TAG=" + deployTag}, "", "deploy", "check")
		if res.code != 1 || strings.Count(res.stderr, hostName) != 1 ||
			strings.Contains(res.stderr, "SITE_HOST is a DNS name") || strings.Contains(res.stderr, inTheZoneFault) {
			t.Errorf("record %q, zone %q: exit %d, stderr %q; want 1 and one fault of the host, that it is empty",
				s.record, s.zone, res.code, res.stderr)
		}
	}
}

// Set and deploy take a host without a zone exactly when it is a DNS name.
func TestAHostIsTakenExactlyWhenItIsADNSName(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	st := newStage(t)
	part := rapid.OneOf(
		rapid.StringMatching(`[A-Za-z0-9]([A-Za-z0-9-]{0,6}[A-Za-z0-9])?`),
		rapid.StringMatching(`[a-z0-9-]{0,4}`),
		rapid.StringMatching(`[a-z0-9]{62,65}`),
	)
	// No quote or carriage return, which have a fault of their own, and no
	// space at the start, which makes the line no setting.
	host := rapid.OneOf(
		rapid.Custom(func(rt *rapid.T) string {
			return strings.Join(rapid.SliceOfN(part, 1, 4).Draw(rt, "parts"), ".")
		}),
		rapid.StringMatching(`[a-zA-Z0-9._:/$(){}=*@;#-][a-zA-Z0-9._:/$(){}=*@;# -]{0,12}`),
	).Filter(func(s string) bool { return s != "" })
	rapid.Check(t, func(rt *rapid.T) {
		name := host.Draw(rt, "host")
		content := withDNS(example, "manual", "", name)
		fits := isDNSName(name)

		st.eng.fresh()
		res := st.set("check", content)
		if fits && res.code != 0 {
			rt.Fatalf("set %q: exit %d, stderr %q; want 0", name, res.code, res.stderr)
		}
		if faults := faultLines(res.stderr); !fits &&
			(res.code != 1 || len(faults) != 1 || !strings.HasSuffix(faults[0], strings.TrimSpace(": "+notADNSName(name)))) {
			rt.Fatalf("set %q: exit %d, faults %q; want 1 and that it is no DNS name", name, res.code, faults)
		}

		storeForDeploy(st, content)
		res = st.runWith([]string{"IMAGE_TAG=" + deployTag}, "", "deploy", "check")
		rendered := len(st.eng.calls("stack config")) > 0
		if rendered != fits || strings.Contains(res.stderr, notADNSName(name)) == fits {
			rt.Fatalf("deploy %q (a DNS name: %v): rendered the stack: %v, stderr %q", name, fits, rendered, res.stderr)
		}
	})
}
