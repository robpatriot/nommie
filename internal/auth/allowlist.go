package auth

import (
	"fmt"
	"strings"
)

// NormalizeEmail returns an email in the form used to store and compare it:
// trimmed and in lower case.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ValidEmail reports whether a normalized email has the shape of one: a
// single @ with something on each side, no space and no wildcard.
func ValidEmail(email string) bool {
	local, domain, found := strings.Cut(email, "@")
	return found && local != "" && validDomain(domain) && !strings.ContainsAny(local, "*, \t\r\n")
}

func validDomain(domain string) bool {
	return domain != "" && !strings.ContainsAny(domain, "@*, \t\r\n")
}

// An Allowlist says which emails may create an account (D-11). The zero
// value is open: it allows every email.
type Allowlist struct {
	emails  map[string]bool
	domains map[string]bool
}

// ParseAllowlist reads a comma-separated list of entries. An entry is an
// exact email or *@domain, which matches every email at that domain; spaces
// around an entry and the case of its letters do not matter. An empty or
// blank value gives the open list. Anything else that is not an entry is an
// error, an empty entry included. The error names the position of each bad
// entry and never repeats one: an entry is personal data.
func ParseAllowlist(value string) (Allowlist, error) {
	if strings.TrimSpace(value) == "" {
		return Allowlist{}, nil
	}
	list := Allowlist{emails: map[string]bool{}, domains: map[string]bool{}}
	var bad []string
	for i, raw := range strings.Split(value, ",") {
		entry := NormalizeEmail(raw)
		domain, wildcard := strings.CutPrefix(entry, "*@")
		switch {
		case wildcard && validDomain(domain):
			list.domains[domain] = true
		case ValidEmail(entry):
			list.emails[entry] = true
		default:
			bad = append(bad, fmt.Sprint(i+1))
		}
	}
	if bad != nil {
		return Allowlist{}, fmt.Errorf("malformed entries at positions %s", strings.Join(bad, ", "))
	}
	return list, nil
}

// Open reports whether the list allows every email.
func (l Allowlist) Open() bool {
	return l.emails == nil && l.domains == nil
}

// Allows reports whether an email may create an account.
func (l Allowlist) Allows(email string) bool {
	if l.Open() {
		return true
	}
	email = NormalizeEmail(email)
	if l.emails[email] {
		return true
	}
	// The domain is what follows the last @, as it is for delivery.
	at := strings.LastIndex(email, "@")
	return at > 0 && l.domains[email[at+1:]]
}
