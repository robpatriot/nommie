//go:build staging

package stagingcheck

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

const rootMarker = `<div id="root">`

// buildMeta matches the page's build id: the production build writes it in.
var buildMeta = regexp.MustCompile(`<meta name="nommie-build" content="([^"]*)"`)

// buildID is the form of a build id: 12 lower-case hex characters.
var buildID = regexp.MustCompile(`^[0-9a-f]{12}$`)

// assetRef matches the files under /assets/ that the page names.
var assetRef = regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`)

func pageAssets(t *testing.T) []string {
	t.Helper()
	_, body := getBody(t, "/", nil)
	var paths []string
	for _, m := range assetRef.FindAllStringSubmatch(body, -1) {
		paths = append(paths, m[1])
	}
	if len(paths) == 0 {
		t.Fatalf("the page names no file under /assets/:\n%s", body)
	}
	return paths
}

// Criterion 10.
func TestRootServesTheApp(t *testing.T) {
	resp, body := getBody(t, "/", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, rootMarker) {
		t.Fatalf("GET / body lacks %s:\n%s", rootMarker, body)
	}
}

// An open page compares its build id with the published page's to offer a
// reload, so the page served carries one.
func TestRootCarriesABuildID(t *testing.T) {
	resp, body := getBody(t, "/", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", resp.StatusCode)
	}
	m := buildMeta.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("GET / body has no nommie-build element:\n%s", body)
	}
	if !buildID.MatchString(m[1]) {
		t.Fatalf("build id = %q, want 12 lower-case hex characters", m[1])
	}
}

// Criterion 12.
func TestSignedOutCallAnswersWithTheAPIsError(t *testing.T) {
	status, header, reply, err := getMe(t.Context(), newClient(nil))
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
	if ct := header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if reply.Code != "unauthenticated" {
		t.Fatalf("code = %q, want unauthenticated", reply.Code)
	}
}

// Criterion 13.
func TestHealthEndpointsAreNotServed(t *testing.T) {
	for _, path := range []string{"/healthz", "/readyz"} {
		resp, _ := getBody(t, path, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, resp.StatusCode)
		}
	}
}

func TestPublishRecordsAreNotServed(t *testing.T) {
	for _, path := range []string{"/.meta/published", "/.meta/", "/.meta"} {
		resp, body := getBody(t, path, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, resp.StatusCode)
		}
		if strings.Contains(body, ".js") {
			t.Errorf("GET %s body names an asset:\n%s", path, body)
		}
	}
}

// Criterion 14.
func TestMissingFilesAnd404sAndFallback(t *testing.T) {
	resp, _ := getBody(t, "/assets/no-such-file-0123456789.js", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET missing asset = %d, want 404", resp.StatusCode)
	}
	for _, path := range []string{"/games/1", "/no/such/page"} {
		resp, body := getBody(t, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, resp.StatusCode)
		}
		if !strings.Contains(body, rootMarker) {
			t.Errorf("GET %s body lacks %s", path, rootMarker)
		}
	}
}

// Criterion 15.
func TestCacheControl(t *testing.T) {
	for _, path := range []string{"/", "/games/1"} {
		resp, _ := getBody(t, path, nil)
		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want no-cache", path, got)
		}
	}
	const want = "public, max-age=31536000, immutable"
	for _, path := range pageAssets(t) {
		resp, _ := getBody(t, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, resp.StatusCode)
		}
		if got := resp.Header.Get("Cache-Control"); got != want {
			t.Errorf("GET %s Cache-Control = %q, want %q", path, got, want)
		}
	}
}

// Criterion 16.
func TestJavaScriptIsCompressed(t *testing.T) {
	var js string
	for _, path := range pageAssets(t) {
		if strings.HasSuffix(path, ".js") {
			js = path
			break
		}
	}
	if js == "" {
		t.Fatal("the page names no JavaScript file")
	}
	resp, _ := getBody(t, js, http.Header{"Accept-Encoding": {"gzip"}})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", js, resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("GET %s Content-Encoding = %q, want gzip", js, got)
	}
}
