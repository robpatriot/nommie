//go:build integration

package auth_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/auth"
)

// The callback removes the cookie that held the attempt, whether or not the
// sign-in succeeds: nothing of a finished attempt stays in the browser.
func TestCallbackRemovesTheAttemptCookie(t *testing.T) {
	t.Parallel()
	const attemptCookie = "nommie_sign_in"
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	b.signIn(person("sub-1", "a@example.test"), "/")

	removed := false
	for _, c := range b.rec.find(t, auth.CallbackPath).cookies {
		if c.Name == attemptCookie && c.MaxAge < 0 {
			removed = true
		}
	}
	if !removed {
		t.Error("the callback did not remove the attempt cookie")
	}
}
