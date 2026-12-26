//go:build integration

package auth_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestSignUpDropsExcessMarks(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	// Marks that join with no letter before them into one character.
	m := func(n int) string { return strings.Repeat("\u0336", n) }
	b := func(n int) string { return strings.Repeat("b", n) }
	cases := []struct {
		name, providerName, want string
	}{
		{"excess marks are dropped", "Zo" + m(9) + " Lee", "Zo" + m(3) + " Lee"},
		{"three marks are kept", "Zo" + m(3), "Zo" + m(3)},
		{"marks are dropped before the cut", "a" + m(30) + b(20), "a" + m(3) + b(16)},
		{"a hidden character does not split a run", "Zo" + m(2) + "\u200b" + m(2), "Zo" + m(3)},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := auth.Identity{Subject: fmt.Sprintf("sub-%d", i), Email: fmt.Sprintf("p%d@example.test", i), EmailVerified: true, Name: tc.providerName}
			_, user := mustSignIn(t, svc, id, t0, "")
			if user.DisplayName != tc.want {
				t.Errorf("DisplayName = %+q, want %+q", user.DisplayName, tc.want)
			}
		})
	}
}
