package deployscripts_test

import (
	"slices"
	"strings"
	"testing"
)

// Criterion 14: with values stored, the rows of SITE_DNS_RECORD and
// SITE_DNS_ZONE show the stored value alone, with no arrow, as a value no
// service holds does; an empty value prints as the name, a colon and a space.
func TestStatusDNSRowsShowTheStoredValueAlone(t *testing.T) {
	t.Parallel()
	host := exampleValues(t)["SITE_HOST"]
	cases := []struct {
		name         string
		record, zone string
		fail         string
	}{
		{"dynamic", "dynamic", "example.com", ""},
		{"manual, zone kept", "manual", "example.com", ""},
		{"manual, zone empty", "manual", "", ""},
		{"the services cannot be listed", "dynamic", "example.com", "service:ls"},
		{"the services cannot be inspected", "manual", "", "service:inspect"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := realStatusStage(t)
			p.applied()
			// A Caddy as the one before this change, holding values that differ
			// from the stored ones: nothing reads them.
			p.keepWithEnv("caddy", "SITE_ADDRESS=https://"+host, "DNS_ZONE=old.org", "DNS_LABEL=old")
			p.storeValues(withDNS(p.example(), c.record, c.zone, ""))
			if c.fail != "" {
				p.eng.set("DOCKER_FAIL", c.fail)
			}
			res := p.status()
			names, got := rows(t, res)
			for name, want := range map[string]string{recordName: c.record, zoneName: c.zone} {
				if got[name] != want {
					t.Errorf("%s: %q; want %q", name, got[name], want)
				}
				if line := name + ": " + want + "\n"; !strings.Contains(res.stdout, "\n"+line) {
					t.Errorf("stdout\n%s\nholds no line %q", res.stdout, line)
				}
				if strings.Contains(got[name], "->") {
					t.Errorf("%s: %q holds an arrow", name, got[name])
				}
			}
			if _, ok := got[labelName]; ok {
				t.Errorf("status shows a %s row", labelName)
			}
			// The rows follow the example's order.
			var want []string
			for _, v := range exampleVariables(t) {
				if strings.HasPrefix(v, "SITE_") {
					want = append(want, v)
				}
			}
			if sites := siteNames(t, names); !slices.Equal(sites, want) {
				t.Errorf("SITE_ rows %v; want %v", sites, want)
			}
			p.wantOnlyLooked(t)
		})
	}
}
