package values

import (
	"regexp"
	"strings"
)

// The rules for the site's name and its DNS record. A deploy writes the
// name, the zone and the label into Caddy's configuration: only DNS names
// pass, so none can add to it. A part of a name is 1 to 63 letters, digits or
// hyphens, beginning and ending with a letter or digit.
const dnsPart = `[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?`

var (
	dnsName = regexp.MustCompile(`^` + dnsPart + `(?:\.` + dnsPart + `)*$`)
	dnsZone = regexp.MustCompile(`^` + dnsPart + `(?:\.` + dnsPart + `)+$`)
)

// DNSLabel is the label of host's record in zone: @ when host is the zone
// itself, and otherwise what comes before .zone, which must be one part or
// more. It reports false when host is not in zone. The record is the site's
// own name, so the label is never a value of its own, which could name
// another record.
func DNSLabel(host, zone string) (string, bool) {
	if host == zone {
		return "@", true
	}
	label, ok := strings.CutSuffix(host, "."+zone)
	if !ok || !dnsName.MatchString(label) {
		return "", false
	}
	return label, true
}
