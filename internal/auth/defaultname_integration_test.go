//go:build integration

package auth_test

import (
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
		{"a named account, then no name", "sub-named", "Ann Lee", "Ann Lee", []string{"", "   ", "\u200b\u3164"}},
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
