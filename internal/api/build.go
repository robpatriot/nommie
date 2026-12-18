package api

import "net/http"

// BuildHeader is the request header in which a page sends its build id. The
// server only logs it, so that the builds still in use can be counted; it
// refuses or answers no request differently for it.
const BuildHeader = "X-Nommie-Build"

// buildIDLength is the length of a build id: 12 lower-case hex characters.
const buildIDLength = 12

// ClientBuild returns the build id a request sent, and whether it sent a
// well-formed one: exactly 12 characters, each 0-9 or a-f. Anything else is
// treated as no id at all, so that nothing a client makes up reaches the log.
func ClientBuild(h http.Header) (id string, sent bool) {
	v := h.Get(BuildHeader)
	if len(v) != buildIDLength {
		return "", false
	}
	for _, c := range []byte(v) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", false
		}
	}
	return v, true
}
