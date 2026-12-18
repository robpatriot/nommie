package api

import (
	"net/http"
	"strconv"
)

// CompatibilityHeader is the request header in which a page sends the
// compatibility number it was built with.
const CompatibilityHeader = "X-Nommie-Compatibility"

// maxCompatibilityDigits bounds the number so that reading it never
// overflows an int.
const maxCompatibilityDigits = 9

// ClientCompatibility returns the number a request sent, and whether it sent a
// well-formed one: one to nine decimal digits and nothing else. A request that
// sent none, or a malformed one, counts as number 0.
func ClientCompatibility(h http.Header) (number int, sent bool) {
	v := h.Get(CompatibilityHeader)
	if v == "" || len(v) > maxCompatibilityDigits {
		return 0, false
	}
	for _, c := range []byte(v) {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		// Nine digits always fit in an int.
		return 0, false
	}
	return n, true
}
