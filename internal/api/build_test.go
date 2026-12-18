package api_test

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

func buildHeader(values ...string) http.Header {
	return http.Header{http.CanonicalHeaderKey(api.BuildHeader): values}
}

func TestBuildHeaderName(t *testing.T) {
	if api.BuildHeader != "X-Nommie-Build" {
		t.Errorf("BuildHeader = %q", api.BuildHeader)
	}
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

// Every position and every character outside 0-9 a-f makes the id malformed.
func TestClientBuildRejectsEveryOtherCharacterAtEveryPosition(t *testing.T) {
	const good = "0123456789ab"
	for i := range len(good) {
		for _, bad := range []byte{'g', 'G', 'A', 'F', 'Z', ' ', '-', '_', '/', ':', '@', '`', '\x00', '\t'} {
			id := []byte(good)
			id[i] = bad
			got, sent := api.ClientBuild(buildHeader(string(id)))
			if got != "" || sent {
				t.Errorf("ClientBuild(%q) = (%q, %v), want (\"\", false)", id, got, sent)
			}
		}
	}
}

// statusOf records the HTTP status of every answer a client gets.
type statusOf struct {
	next http.RoundTripper
	mu   sync.Mutex
	got  []int
}

func (s *statusOf) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := s.next.RoundTrip(r)
	if err == nil {
		s.mu.Lock()
		s.got = append(s.got, res.StatusCode)
		s.mu.Unlock()
	}
	return res, err
}

// Criterion 18: no request is refused or answered differently for its build
// header. A GetMe with no session that sends the compatibility number is
// answered the same whether the build header is well-formed, malformed or
// missing.
func TestTheBuildHeaderChangesNoAnswer(t *testing.T) {
	h := api.NewHandler(api.Config{Log: discard(), Auth: signedOutOnly(t), Limits: api.DefaultLimits})
	srv := start(t, h)

	type answer struct {
		status int
		code   connect.Code
		detail string
	}
	ask := func(t *testing.T, header http.Header) answer {
		t.Helper()
		rec := &statusOf{next: srv.Client().Transport}
		hc := &http.Client{Transport: rec}
		_, err := callUnary(t, srv.URL, hc, header)
		if err == nil {
			t.Fatal("the call succeeded with no session")
		}
		var ce *connect.Error
		if !errors.As(err, &ce) {
			t.Fatalf("error %v, want a connect error", err)
		}
		var detail string
		for _, d := range ce.Details() {
			msg, verr := d.Value()
			if verr != nil {
				t.Fatal(verr)
			}
			if d, ok := msg.(*nommiev1.ErrorDetail); ok {
				detail = d.GetCode().String()
			}
		}
		if len(rec.got) != 1 {
			t.Fatalf("%d answers recorded, want 1", len(rec.got))
		}
		return answer{rec.got[0], ce.Code(), detail + "|" + ce.Message()}
	}

	none := ask(t, nil)
	for name, header := range map[string]http.Header{
		"a well-formed id":             buildHeader("0123456789ab"),
		"another well-formed id":       buildHeader("ffffffffffff"),
		"an upper-case id":             buildHeader("0123456789AB"),
		"a short id":                   buildHeader("0123"),
		"an empty id":                  buildHeader(""),
		"a long id":                    buildHeader(strings.Repeat("a", 500)),
		"text that is no id":           buildHeader("not an id at all"),
		"a header named with no value": buildHeader(),
	} {
		t.Run(name, func(t *testing.T) {
			if got := ask(t, header); got != none {
				t.Errorf("answered %+v, want %+v as with no build header", got, none)
			}
		})
	}
}
