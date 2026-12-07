package auth_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/auth"
)

// The names are pinned as written out: a browser holds cookies under them,
// so a change signs everyone out. An https site's name never depends on its
// port; a plain-http site's does, so that two on one machine keep apart.
func TestSessionCookieName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		publicURL string
		want      string
	}{
		{"https://nommie.example", "__Host-nommie_session"},
		{"https://nommie.example:8443", "__Host-nommie_session"},
		{"http://localhost", "nommie_session"},
		{"http://localhost:8080", "nommie_session_8080"},
		{"http://localhost:8180", "nommie_session_8180"},
		{"http://[::1]:8080", "nommie_session_8080"},
	}
	for _, tt := range tests {
		if got := auth.SessionCookieName(tt.publicURL); got != tt.want {
			t.Errorf("SessionCookieName(%q) = %q, want %q", tt.publicURL, got, tt.want)
		}
	}
}
