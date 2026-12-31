// Package values holds the rules for the values of a public environment,
// which are stored in the swarm in the form of deploy/public.env.example. The
// values are checked as they are stored and again by each deploy, which may
// read values that an older version stored.
//
// A value is taken literally, to the end of its line: $, quotes, * and spaces
// mean nothing, and nothing in it is ever run.
package values

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	setting     = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)
	number      = regexp.MustCompile(`^[1-9][0-9]*$`)
	shortNumber = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
)

// IsShortNumber says whether text is a number that a command of the program takes
// in a setting: a whole number above 0, of at most nine digits. The poller
// reads its stored interval so, and one given a longer number would end each
// time Swarm starts it.
func IsShortNumber(text string) bool { return shortNumber.MatchString(text) }

// Names are the variables that the text of the example lists, in its order.
func Names(example string) []string {
	var out []string
	for line := range strings.Lines(example) {
		if m := setting.FindStringSubmatch(strings.TrimSuffix(line, "\n")); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// Stored reads the variables of names from values as they are stored. A
// variable that is not in names is ignored, as is a line of any other form,
// and of a variable stored twice the last counts.
func Stored(text string, names []string) map[string]string {
	out := map[string]string{}
	for line := range strings.Lines(text) {
		m := setting.FindStringSubmatch(strings.TrimSuffix(line, "\n"))
		if m != nil && slices.Contains(names, m[1]) {
			out[m[1]] = m[2]
		}
	}
	return out
}

// Fault is one thing wrong with a variable. Reason never quotes a value,
// since it goes on to logs, a label and the database; Quoting may, for a
// deploy's own log.
type Fault struct {
	Variable        string
	Reason, Quoting string
	kind            kind
}

type kind int

const (
	missing kind = iota
	empty
	other   // not one of a variable's words, or no number
	noName  // a host or zone that is no DNS name
	outside // a host that is not in the zone
)

// Faults lists what is wrong with stored values, given for the variables in
// names.
func Faults(stored map[string]string, names []string) []Fault {
	var out []Fault
	add := func(k kind, variable, reason, quoted string) {
		f := Fault{Variable: variable, Reason: variable + " " + reason, kind: k}
		f.Quoting = f.Reason
		if quoted != "" {
			f.Quoting += ", not " + quoted
		}
		out = append(out, f)
	}

	for _, name := range names {
		value, ok := stored[name]
		switch {
		case !ok:
			add(missing, name, "is missing", "")
		case value == "" && !mayBeEmpty(name, stored):
			add(empty, name, "is empty", "")
		}
	}
	for _, w := range []struct{ variable, first, second string }{
		{"SITE_DEPLOYS", "poll", "manual"},
		{"SITE_ACCEPTS", "candidates", "releases"},
		{"SITE_DNS_RECORD", "dynamic", "manual"},
	} {
		if v := stored[w.variable]; v != "" && v != w.first && v != w.second {
			add(other, w.variable, "is "+w.first+" or "+w.second, v)
		}
	}

	host, zone := stored["SITE_HOST"], stored["SITE_DNS_ZONE"]
	hostFits, zoneFits := dnsName.MatchString(host), dnsZone.MatchString(zone)
	if host != "" && !hostFits {
		add(noName, "SITE_HOST", "is a DNS name", host)
	}
	if zone != "" && !zoneFits {
		add(noName, "SITE_DNS_ZONE", "is a DNS name of two parts or more", zone)
	}
	if hostFits && zoneFits {
		if _, in := DNSLabel(host, zone); !in {
			out = append(out, Fault{
				Variable: "SITE_HOST",
				Reason:   "SITE_HOST is SITE_DNS_ZONE or a DNS name in it",
				Quoting:  fmt.Sprintf("SITE_HOST is SITE_DNS_ZONE, %s, or a DNS name in it, not %s", zone, host),
				kind:     outside,
			})
		}
	}

	if v := stored["SITE_POLL_INTERVAL"]; v != "" && !IsShortNumber(v) {
		add(other, "SITE_POLL_INTERVAL", "is a whole number of seconds above 0, of at most nine digits", v)
	}
	if v := stored["SITE_BACKENDS"]; v != "" && !number.MatchString(v) {
		add(other, "SITE_BACKENDS", "is a whole number above 0", v)
	}
	return out
}

// mayBeEmpty reports whether a variable may be stored with no value.
func mayBeEmpty(name string, stored map[string]string) bool {
	switch name {
	case "SITE_ALLOWED_EMAILS": // Anyone may sign up: a choice.
		return true
	case "SITE_DNS_ZONE":
		// Only dynamic needs the record: with SITE_DNS_RECORD faulty, its
		// own fault is the one reported.
		return stored["SITE_DNS_RECORD"] != "dynamic"
	}
	return false
}

// spaces are the characters that count as white space in a file of values.
const spaces = " \t\v\f\r"

// FileFaults lists what is wrong with a file of values given to be stored, in
// the texts that may quote a value, each with the number of its line where it
// has one. Each line is judged for its form, an empty value and a quote, so
// a faulty line is a fault though a later one of the same name is good; the
// other rules look at the last. A quote or a carriage return is refused
// because a file written for the shell would otherwise change its meaning
// unnoticed.
func FileFaults(text string, names []string) []string {
	var out []string
	given, at := map[string]string{}, map[string]int{}
	n := 0
	for line := range strings.Lines(text) {
		n++
		line = strings.TrimSuffix(line, "\n")
		if strings.Trim(line, spaces) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := setting.FindStringSubmatch(line)
		if m == nil || m[2] != "" && strings.Contains(spaces, m[2][:1]) {
			out = append(out, fmt.Sprintf("line %d is not blank, a comment beginning #, or NAME=value with no spaces around the =", n))
			continue
		}
		name, value := m[1], m[2]
		if !slices.Contains(names, name) {
			out = append(out, fmt.Sprintf("line %d: %s is not a variable of deploy/public.env.example", n, name))
			continue
		}
		given[name], at[name] = value, n
		switch {
		case quoted(value):
			out = append(out, fmt.Sprintf("line %d: the value of %s holds a quote or a carriage return", n, name))
		// Whether the zone may be empty depends on SITE_DNS_RECORD, which may
		// come later in the file.
		case value == "" && name != "SITE_ALLOWED_EMAILS" && name != "SITE_DNS_ZONE":
			out = append(out, fmt.Sprintf("line %d: %s is empty", n, name))
		}
	}

	faults := Faults(given, names)
	// Those of the host and then the zone, which need the whole file, come
	// last.
	place := func(f Fault) int {
		at := slices.Index(names, f.Variable)
		switch {
		case !ofWholeFile(f):
			return at
		case f.Variable == "SITE_HOST":
			return len(names)
		default:
			return len(names) + 1
		}
	}
	slices.SortStableFunc(faults, func(a, b Fault) int { return place(a) - place(b) })
	for _, f := range faults {
		switch {
		case f.kind == empty && f.Variable != "SITE_DNS_ZONE": // Said of its line.
		case f.kind == noName && quoted(given[f.Variable]): // The quote is its fault.
		case ofWholeFile(f):
			out = append(out, fmt.Sprintf("line %d: %s", at[f.Variable], f.Quoting))
		default:
			out = append(out, f.Quoting)
		}
	}
	return out
}

func ofWholeFile(f Fault) bool {
	return f.kind == noName || f.kind == outside || f.kind == empty && f.Variable == "SITE_DNS_ZONE"
}

func quoted(value string) bool { return strings.ContainsAny(value, "\"'\r") }
