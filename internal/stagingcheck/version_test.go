//go:build staging

package stagingcheck

import (
	"encoding/json"
	"strings"
	"testing"
)

// GET /api/version, with no session, answers the tag of the image the backend
// service runs.
func TestVersionEndpointAnswersBackendTag(t *testing.T) {
	tag := backendTag(t)
	resp, body := getBody(t, "/api/version", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/version = %d, want 200: %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decoding %q: %v", body, err)
	}
	if len(got) != 1 || got["commit"] != tag {
		t.Errorf("body = %q, want {\"commit\":%q}", body, tag)
	}
}
