package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/api"
)

func buildHeader(values ...string) http.Header {
	return http.Header{http.CanonicalHeaderKey(api.BuildHeader): values}
}

// ClientBuild returns the header's value only when it is exactly 12 characters,
// each 0-9 or a-f.
func TestClientBuildReadsAWellFormedId(t *testing.T) {
	cases := []struct {
		name   string
		header http.Header
		id     string
		sent   bool
	}{
		{"digits and letters", buildHeader("0123456789ab"), "0123456789ab", true},
		{"all digits", buildHeader("000000000000"), "000000000000", true},
		{"all letters", buildHeader("abcdefabcdef"), "abcdefabcdef", true},
		{"no headers at all", http.Header{}, "", false},
		{"header named, no value", buildHeader(), "", false},
		{"empty", buildHeader(""), "", false},
		{"11 characters", buildHeader("0123456789a"), "", false},
		{"13 characters", buildHeader("0123456789abc"), "", false},
		{"upper-case letter", buildHeader("0123456789aB"), "", false},
		{"all upper case", buildHeader("ABCDEFABCDEF"), "", false},
		{"letter after f", buildHeader("0123456789ag"), "", false},
		{"space", buildHeader("0123456789a "), "", false},
		{"leading space", buildHeader(" 0123456789a"), "", false},
		{"dash", buildHeader("0123456789a-"), "", false},
		{"newline", buildHeader("0123456789a\n"), "", false},
		{"non-ASCII digit", buildHeader("0123456789a١"), "", false},
		{"12 bytes of multi-byte characters", buildHeader(strings.Repeat("é", 6)), "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, sent := api.ClientBuild(c.header)
			if id != c.id || sent != c.sent {
				t.Errorf("ClientBuild = (%q, %v), want (%q, %v)", id, sent, c.id, c.sent)
			}
		})
	}
}
