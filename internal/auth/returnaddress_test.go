package auth_test

import (
	"net/url"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/auth"
)

func TestReturnAddressAccepted(t *testing.T) {
	for _, address := range []string{
		"/",
		"/games",
		"/games/12",
		"/games/12/",
		"/games/12?tab=scores",
		"/games/12?tab=scores&seat=2",
		"/games/12#bids",
		"/games/12?tab=scores#bids",
		"/lobby?name=a%20b",
		"/apiary",
		"/application/api/x",
		"/a.b",
		"/a/.hidden",
		"/a/b..c",
		"/..a/x",
		"/file.txt?x=../y",
		"/page#../section",
	} {
		if got := auth.ReturnAddress(address); got != address {
			t.Errorf("ReturnAddress(%q) = %q, want it unchanged", address, got)
		}
	}
}

func TestReturnAddressRefused(t *testing.T) {
	for _, address := range []string{
		"",
		"games/12",
		"//evil.test",
		"//evil.test/games",
		"///evil.test",
		"/\\evil.test",
		"\\\\evil.test",
		"\\evil.test",
		"/\\/evil.test",
		"/\t/evil.test",
		"/\n/evil.test",
		"https://evil.test/",
		"http://evil.test/games/1",
		"HTTPS://evil.test",
		"javascript:alert(1)",
		"data:text/html,x",
		"mailto:a@example.test",
		" https://evil.test",
		"/api/",
		"/api/auth/sign-out",
		"/api/auth/sign-in?return_to=/",
		"/api/anything#x",
		"/.",
		"/..",
		"/./games",
		"/../games",
		"/games/./1",
		"/games/../admin",
		"/games/..",
		"/games/.",
		"/%2e",
		"/%2e%2e",
		"/%2E%2E/games",
		"/games/%2e%2e/admin",
		"/games/%2e/1",
		"/games/.%2e/admin",
		"/games/%2e./admin",
		"/games/%2E/1?x=1",
		"/games/../admin?x=1#y",
	} {
		if got := auth.ReturnAddress(address); got != "/" {
			t.Errorf("ReturnAddress(%q) = %q, want \"/\"", address, got)
		}
	}
}

// pieces are the parts hostile addresses are built from.
var pieces = []string{
	"/", "//", "\\", ".", "..", ":", "@", "?", "#", "%2f", "%5c", "%09", "%0a", "%2e", "%2E", "/./", "/../",
	"\t", "\n", "\r", " ", "http", "https", "evil.test", "api", "x", "a", "0",
	"javascript", "=", "&", "\x00", "é",
}

func TestReturnAddressStaysOnThisSite(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var input string
		if rapid.Bool().Draw(t, "free") {
			input = rapid.String().Draw(t, "input")
		} else {
			input = strings.Join(rapid.SliceOfN(rapid.SampledFrom(pieces), 0, 8).Draw(t, "pieces"), "")
		}
		got := auth.ReturnAddress(input)

		if !strings.HasPrefix(got, "/") {
			t.Fatalf("ReturnAddress(%q) = %q: not a path", input, got)
		}
		if strings.HasPrefix(got, "//") {
			t.Fatalf("ReturnAddress(%q) = %q: starts with two slashes", input, got)
		}
		if strings.Contains(got, "\\") {
			t.Fatalf("ReturnAddress(%q) = %q: holds a backslash", input, got)
		}
		if strings.HasPrefix(got, "/api/") {
			t.Fatalf("ReturnAddress(%q) = %q: under /api/", input, got)
		}
		// A browser drops tabs and line breaks from an address, so the result
		// must stay on this site once they are gone.
		stripped := strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(got)
		if strings.HasPrefix(stripped, "//") || strings.HasPrefix(stripped, "/\\") {
			t.Fatalf("ReturnAddress(%q) = %q: leaves the site once tabs and breaks are dropped", input, got)
		}
		path, _, _ := strings.Cut(got, "?")
		path, _, _ = strings.Cut(path, "#")
		for segment := range strings.SplitSeq(path, "/") {
			decoded, err := url.PathUnescape(segment)
			if err != nil {
				decoded = segment
			}
			if decoded == "." || decoded == ".." {
				t.Fatalf("ReturnAddress(%q) = %q: holds a %q segment", input, got, decoded)
			}
		}
		if again := auth.ReturnAddress(got); again != got {
			t.Fatalf("ReturnAddress is not stable: %q gave %q, which gives %q", input, got, again)
		}
	})
}

func TestReturnAddressKeepsPagesOnThisSite(t *testing.T) {
	segment := rapid.StringMatching(`[a-z0-9]{1,8}`)
	rapid.Check(t, func(t *rapid.T) {
		segments := rapid.SliceOfN(segment, 1, 4).Draw(t, "segments")
		address := "/" + strings.Join(segments, "/")
		if rapid.Bool().Draw(t, "query") {
			address += "?" + segment.Draw(t, "key") + "=" + segment.Draw(t, "value")
		}
		if rapid.Bool().Draw(t, "fragment") {
			address += "#" + segment.Draw(t, "fragment text")
		}
		if segments[0] == "api" {
			if got := auth.ReturnAddress(address); got != "/" {
				t.Fatalf("ReturnAddress(%q) = %q, want \"/\"", address, got)
			}
			return
		}
		if got := auth.ReturnAddress(address); got != address {
			t.Fatalf("ReturnAddress(%q) = %q, want it unchanged", address, got)
		}
	})
}
