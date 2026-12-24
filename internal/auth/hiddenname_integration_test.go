//go:build integration

package auth_test

import (
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/nametext"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestSignUpCleansTheDisplayName(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	a := func(n int) string { return strings.Repeat("a", n) }
	cases := []struct {
		name, email, providerName, want string
	}{
		{"a control character is removed", "a@example.test", "Al\x00ice", "Alice"},
		{"a tab becomes a space", "b@example.test", "Ann\tLee", "Ann Lee"},
		{"direction changers are removed", "c@example.test", "\u202eAnn\u200f", "Ann"},
		{"two spaces left side by side become one", "d@example.test", "Ann \u200b Lee", "Ann Lee"},
		{"a space left at an end is removed", "e@example.test", "\u200b Ann \u3164", "Ann"},
		{"emoji are kept", "f@example.test", "Sam \u2764\ufe0f\u200d\U0001f525", "Sam \u2764\ufe0f\u200d\U0001f525"},
		{"a subdivision flag loses its tags", "g@example.test",
			"Tom \U0001f3f4\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f", "Tom \U0001f3f4"},
		{"cut after cleaning", "h@example.test", strings.Repeat("\u200b", 15) + a(25), a(20)},
		{"a joiner the cut leaves is removed", "i@example.test", a(18) + "\U0001f468\u200d\U0001f469", a(18) + "\U0001f468"},
		{"a space the cut leaves is removed", "j@example.test", a(19) + " \u200bbbb", a(19)},
		{"nothing left uses the email", "kim@example.test", "\u200b\u3164 \u2800\t\ufe0f", "kim"},
		{"the email's part is cleaned", "lee\u200bann@example.test", "", "leeann"},
		{"the email's part is cleaned when the name is all hidden", "mo\u202ejo@example.test", "\u200b", "mojo"},
		{"the email's part is cut", "abcdefghijklmnopqrs\u200btuvwxyz@example.test", "\u200b", "abcdefghijklmnopqrst"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := auth.Identity{Subject: fmt.Sprintf("sub-%d", i), Email: tc.email, EmailVerified: true, Name: tc.providerName}
			_, user := mustSignIn(t, svc, id, t0, "")
			if user.DisplayName != tc.want {
				t.Errorf("DisplayName = %+q, want %+q", user.DisplayName, tc.want)
			}
			if err := nametext.Check(user.DisplayName); err != nil {
				t.Errorf("the stored name %+q: %v", user.DisplayName, err)
			}
		})
	}
}

// For any mix of letters, emoji, whitespace and hidden characters, the name is
// tidied, cleaned and cut.
func TestSignUpNameRuleForAnyMix(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	type piece struct{ in, out string }
	var pieces []piece
	for _, s := range []string{
		"a", "b", "\u00e9", "\u65e5", "\u2764\ufe0f", "\U0001f468\u200d\U0001f469\u200d\U0001f467",
		"\u2764\ufe0f\u200d\U0001f525", "\U0001f1eb\U0001f1f7",
	} {
		pieces = append(pieces, piece{s, s})
	}
	for _, s := range []string{" ", "  ", "\t", "\n"} {
		pieces = append(pieces, piece{s, " "})
	}
	for _, s := range []string{"\x00", "\x07", "\u200b", "\u202e", "\u3164", "\ufeff", "\U000e0041"} {
		pieces = append(pieces, piece{s, ""})
	}
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		var in, clean strings.Builder
		for _, p := range rapid.SliceOfN(rapid.SampledFrom(pieces), 0, 30).Draw(rt, "pieces") {
			in.WriteString(p.in)
			clean.WriteString(p.out)
		}
		want := strings.Join(strings.Fields(clean.String()), " ")
		if r := []rune(want); len(r) > 20 {
			want = strings.TrimRight(string(r[:20]), " \u200d")
		}
		if want == "" {
			want = "fallback"
		}
		n++
		id := auth.Identity{Subject: fmt.Sprintf("sub-%d", n), Email: "fallback@example.test", EmailVerified: true, Name: in.String()}
		_, user, err := svc.SignIn(t.Context(), id, t0, "")
		if err != nil {
			rt.Fatalf("name %+q: %v", in.String(), err)
		}
		if user.DisplayName != want {
			rt.Fatalf("name %+q was stored as %+q, want %+q", in.String(), user.DisplayName, want)
		}
		if err := nametext.Check(user.DisplayName); err != nil {
			rt.Fatalf("the stored name %+q: %v", user.DisplayName, err)
		}
	})
}
