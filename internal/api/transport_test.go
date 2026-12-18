package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/trace"
)

const getMePath = api.Prefix + getMe

// maxRequest is "a request message may be 64 KiB at most".
const maxRequest = 64 << 10

// transportServer serves the whole API handler with a service that holds no
// database, which suffices for requests that never get as far as a session.
func transportServer(t *testing.T) string {
	t.Helper()
	h := api.NewHandler(api.Config{
		Log:    discard(),
		Auth:   signedOutOnly(t),
		Limits: api.DefaultLimits,
	})
	return start(t, h).URL
}

// post sends a request with the headers, as callUnary sends them.
func post(t *testing.T, url, contentType string, body []byte, header http.Header) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	maps.Copy(req.Header, requestHeader(header))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer func() { _ = res.Body.Close() }()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("reading the response: %v", err)
	}
	return res, out
}

// requireBare checks an answer the transport wrote on its own: it carries the
// trace id and holds no ErrorDetail.
func requireBare(t *testing.T, res *http.Response, body []byte) {
	t.Helper()
	if got := res.Header.Get(trace.Header); !trace.Valid(got) {
		t.Errorf("%s = %q, want a well-formed trace id", trace.Header, got)
	}
	text := string(body)
	if strings.Contains(text, "ErrorDetail") || strings.Contains(text, `"details"`) {
		t.Errorf("the body holds an error detail: %s", text)
	}
}

// connectCode reads the code of a Connect error body.
func connectCode(t *testing.T, body []byte) string {
	t.Helper()
	var parsed struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("the body is not a Connect error: %v: %q", err, body)
	}
	return parsed.Code
}

// messageOf returns a binary message of exactly size bytes that decodes as
// an empty GetMeRequest: one unknown field that holds the rest.
func messageOf(size int) []byte {
	// Field 1000, length-delimited: tag 0xC2 0x3E, then a three-byte length.
	const overhead = 5
	n := size - overhead
	msg := []byte{0xC2, 0x3E, byte(n&0x7f | 0x80), byte((n>>7)&0x7f | 0x80), byte(n >> 14)}
	return append(msg, make([]byte, n)...)
}

func TestAMessageOfTheLimitIsAccepted(t *testing.T) {
	url := transportServer(t)
	res, body := post(t, url+getMePath, "application/proto", messageOf(maxRequest), nil)
	// Nobody is signed in, so a message that was read is answered so.
	if got := connectCode(t, body); got != "unauthenticated" {
		t.Errorf("a message of exactly 64 KiB: code %q (status %d), want unauthenticated", got, res.StatusCode)
	}
}

func TestAMessageOverTheLimitIsRefusedByTheTransport(t *testing.T) {
	url := transportServer(t)
	res, body := post(t, url+getMePath, "application/proto", messageOf(maxRequest+1), nil)
	if got := connectCode(t, body); got != "resource_exhausted" {
		t.Errorf("code %q (status %d), want resource_exhausted", got, res.StatusCode)
	}
	requireBare(t, res, body)
}

func TestABodyThatCannotBeDecodedIsRefusedByTheTransport(t *testing.T) {
	url := transportServer(t)
	for name, c := range map[string]struct {
		contentType string
		body        string
	}{
		"json":  {"application/json", "{not json"},
		"proto": {"application/proto", "\xff\xff\xff\xff\xff"},
	} {
		t.Run(name, func(t *testing.T) {
			res, body := post(t, url+getMePath, c.contentType, []byte(c.body), nil)
			if got := connectCode(t, body); got != "invalid_argument" {
				t.Errorf("code %q (status %d), want invalid_argument", got, res.StatusCode)
			}
			requireBare(t, res, body)
		})
	}
}

func TestAMalformedTimeoutIsRefusedByTheTransport(t *testing.T) {
	url := transportServer(t)
	res, body := post(t, url+getMePath, "application/json", []byte("{}"), http.Header{"Connect-Timeout-Ms": {"soon"}})
	if got := connectCode(t, body); got != "invalid_argument" {
		t.Errorf("code %q (status %d), want invalid_argument", got, res.StatusCode)
	}
	requireBare(t, res, body)
}

func TestAnUnknownContentTypeIsRefusedByTheTransport(t *testing.T) {
	url := transportServer(t)
	res, body := post(t, url+getMePath, "text/plain", []byte("hello"), nil)
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("status %d, want 415", res.StatusCode)
	}
	requireBare(t, res, body)
}

func TestAnUnknownPathUnderAPIIsA404(t *testing.T) {
	url := transportServer(t)
	for _, path := range []string{
		api.Prefix + "/nothing",
		api.Prefix + "/nommie.v1.UserService/Nothing",
		api.Prefix + "/nommie.v1.NoService/GetMe",
		api.Prefix + "/",
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(method+" "+path, func(t *testing.T) {
				req, err := http.NewRequestWithContext(t.Context(), method, url+path, strings.NewReader("{}"))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = res.Body.Close() }()
				body, _ := io.ReadAll(res.Body)
				if res.StatusCode != http.StatusNotFound {
					t.Errorf("status %d, want 404", res.StatusCode)
				}
				requireBare(t, res, body)
			})
		}
	}
}
