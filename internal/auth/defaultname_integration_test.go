//go:build integration

package auth_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/testdb"
)

// An existing account keeps its name, whatever the provider gives later.
func TestLaterSignInKeepsTheNameWhateverTheProviderGives(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	cases := []struct {
		name, subject, first, want string
		later                      []string
	}{
		{"a named account, then no name and another", "sub-named", "Ann Lee", "Ann Lee", []string{"", "Ben Lee"}},
		{"an account called Player, then a name", "sub-unnamed", "", "Player", []string{"Ann Lee", ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := auth.Identity{Subject: tc.subject, Email: tc.subject + "@example.test", EmailVerified: true, Name: tc.first}
			_, user := mustSignIn(t, svc, id, t0, "")
			if user.DisplayName != tc.want {
				t.Fatalf("DisplayName at sign-up = %q, want %q", user.DisplayName, tc.want)
			}
			for i, later := range tc.later {
				id.Name = later
				at := t0.Add(day)
				token, again := mustSignIn(t, svc, id, at, "")
				if again.ID != user.ID || again.DisplayName != tc.want {
					t.Errorf("later sign-in %d, name %+q: user %d called %q, want user %d called %q",
						i, later, again.ID, again.DisplayName, user.ID, tc.want)
				}
				stored, err := svc.Authenticate(t.Context(), token, at)
				if err != nil {
					t.Fatalf("Authenticate: %v", err)
				}
				if stored.DisplayName != tc.want {
					t.Errorf("stored name after the provider gave %+q = %q, want %q", later, stored.DisplayName, tc.want)
				}
			}
		})
	}
}

// A new account's name is cleaned and cut, since nobody is there to correct
// it, and is never made from the email. nametext decides what is removed.
func TestSignUpCleansTheDisplayName(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	a := func(n int) string { return strings.Repeat("a", n) }
	for i, tc := range []struct {
		name, providerName, want string
	}{
		{"spaces, hidden characters and excess marks", " Zo" + strings.Repeat("\u0336", 9) + "\t\u200b Lee\u202e", "Zo" + strings.Repeat("\u0336", 3) + " Lee"},
		{"cut to 20 characters, not bytes, after cleaning", strings.Repeat("\u200b", 15) + strings.Repeat("é", 25), strings.Repeat("é", 20)},
		{"a joiner that the cut leaves at the end", a(18) + "\U0001f468\u200d\U0001f469", a(18) + "\U0001f468"},
		{"a space that the cut leaves at the end", a(19) + " bbb", a(19)},
		{"nothing left", "\u200b\u3164 \t", "Player"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := auth.Identity{Subject: fmt.Sprintf("sub-%d", i), Email: fmt.Sprintf("p%d@example.test", i), EmailVerified: true, Name: tc.providerName}
			if _, user := mustSignIn(t, svc, id, t0, ""); user.DisplayName != tc.want {
				t.Errorf("DisplayName = %+q, want %+q", user.DisplayName, tc.want)
			}
		})
	}
}
