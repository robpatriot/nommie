//go:build staging

package stagingcheck

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/gen/compatibility"
)

const (
	policyHeader     = "Content-Security-Policy"
	reportOnlyHeader = "Content-Security-Policy-Report-Only"
	hstsHeader       = "Strict-Transport-Security"
)

// sitePolicy is the policy the site is to send, hash being the base64 SHA-256
// of the page's inline script.
func sitePolicy(hash string) string {
	return "default-src 'none'; script-src 'self' 'sha256-" + hash + "'; style-src 'self'; " +
		"img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; " +
		"form-action 'none'; frame-ancestors 'none'"
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	scriptTag   = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	scriptFrom  = regexp.MustCompile(`(?i)\ssrc\s*=`)
	policyHash  = regexp.MustCompile(`'sha256-([^']*)'`)
)

// inlineScriptHash is the hash of the one inline script of the page served at
// /, as a browser takes it: over the text between the tags.
func inlineScriptHash(t *testing.T) string {
	t.Helper()
	resp, body := getBody(t, "/", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", resp.StatusCode)
	}
	var inline []string
	for _, m := range scriptTag.FindAllStringSubmatch(htmlComment.ReplaceAllString(body, ""), -1) {
		if !scriptFrom.MatchString(m[1]) {
			inline = append(inline, m[2])
		}
	}
	if len(inline) != 1 {
		t.Fatalf("the page has %d inline scripts, want one:\n%s", len(inline), body)
	}
	sum := sha256.Sum256([]byte(inline[0]))
	return base64.StdEncoding.EncodeToString(sum[:])
}

type siteAnswer struct {
	what   string
	header http.Header
}

// siteAnswers asks the site for one answer of each kind, and fails unless each
// is of the kind it stands for.
func siteAnswers(t *testing.T) []siteAnswer {
	t.Helper()
	var answers []siteAnswer
	get := func(path string, status int, header http.Header) {
		t.Helper()
		resp, _ := getBody(t, path, header)
		if resp.StatusCode != status {
			t.Errorf("GET %s = %d, want %d", path, resp.StatusCode, status)
		}
		answers = append(answers, siteAnswer{"GET " + path, resp.Header})
	}
	get("/", http.StatusOK, nil)
	get("/games/1", http.StatusOK, nil)
	for _, asset := range pageAssets(t) {
		get(asset, http.StatusOK, nil)
	}
	get("/assets/no-such-file-0123456789.js", http.StatusNotFound, nil)
	get("/healthz", http.StatusNotFound, nil)

	status, header, _, err := getMe(t.Context(), newClient(nil))
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusUnauthorized {
		t.Errorf("signed-out GetMe = %d, want 401", status)
	}
	answers = append(answers, siteAnswer{"signed-out GetMe", header})

	// As a page sends it, so that the path is what the answer is about.
	page := http.Header{}
	page.Set(api.CompatibilityHeader, strconv.Itoa(compatibility.Number))
	get("/api/no-such-path", http.StatusNotFound, page)
	return answers
}

func TestEveryAnswerCarriesTheSecurityHeaders(t *testing.T) {
	policy := sitePolicy(inlineScriptHash(t))
	for _, a := range siteAnswers(t) {
		for name, want := range map[string]string{
			policyHeader:             policy,
			"X-Content-Type-Options": "nosniff",
			"Referrer-Policy":        "same-origin",
		} {
			if got := a.header.Values(name); !slices.Equal(got, []string{want}) {
				t.Errorf("%s: %s is %q, want %q, once", a.what, name, got, want)
			}
		}
	}
}

func TestNoAnswerCarriesHSTSOrAReportOnlyPolicy(t *testing.T) {
	for _, a := range siteAnswers(t) {
		for _, name := range []string{hstsHeader, reportOnlyHeader} {
			if got := a.header.Values(name); len(got) != 0 {
				t.Errorf("%s carries %s %q, want none", a.what, name, got)
			}
		}
	}
}

func TestPolicyHashIsThatOfThePagesInlineScript(t *testing.T) {
	want := inlineScriptHash(t)
	resp, _ := getBody(t, "/", nil)
	policy := strings.Join(resp.Header.Values(policyHeader), ", ")
	var got []string
	for _, m := range policyHash.FindAllStringSubmatch(policy, -1) {
		got = append(got, m[1])
	}
	if !slices.Equal(got, []string{want}) {
		t.Errorf("the policy %q holds the hashes %q, want %q alone", policy, got, want)
	}
}
