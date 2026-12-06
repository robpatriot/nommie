package auth_test

import (
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/auth"
)

func TestAllowlistOpen(t *testing.T) {
	var zero auth.Allowlist
	lists := map[string]auth.Allowlist{"zero value": zero}
	for _, value := range []string{"", " ", "   \t "} {
		list, err := auth.ParseAllowlist(value)
		if err != nil {
			t.Fatalf("ParseAllowlist(%q): %v", value, err)
		}
		lists[value] = list
	}
	for name, list := range lists {
		t.Run(name, func(t *testing.T) {
			if !list.Open() {
				t.Error("Open() = false, want true")
			}
			for _, email := range []string{"anyone@example.test", "x@y.test"} {
				if !list.Allows(email) {
					t.Errorf("Allows(%q) = false on an open list", email)
				}
			}
		})
	}
}

func TestAllowlistEntries(t *testing.T) {
	list, err := auth.ParseAllowlist("alice@example.test, *@corp.test ,Bob@Example.TEST")
	if err != nil {
		t.Fatal(err)
	}
	if list.Open() {
		t.Error("a list with entries is open")
	}
	cases := []struct {
		email string
		want  bool
	}{
		{"alice@example.test", true},
		{"bob@example.test", true}, // the case of an entry does not matter
		{"carol@example.test", false},
		{"alice@other.test", false},
		{"anyone@corp.test", true},
		{"someone.else@corp.test", true},
		{"anyone@corp.test.other", false},
		{"anyone@notcorp.test", false},
		{"anyone@dept.corp.test", false}, // a domain entry does not cover subdomains
		{"corp.test@example.test", false},
	}
	for _, tc := range cases {
		if got := list.Allows(tc.email); got != tc.want {
			t.Errorf("Allows(%q) = %v, want %v", tc.email, got, tc.want)
		}
	}
}

func TestAllowlistSingleEntry(t *testing.T) {
	for _, value := range []string{"only@example.test", "  only@example.test  ", "ONLY@EXAMPLE.TEST"} {
		list, err := auth.ParseAllowlist(value)
		if err != nil {
			t.Fatalf("ParseAllowlist(%q): %v", value, err)
		}
		if !list.Allows("only@example.test") {
			t.Errorf("%q does not allow only@example.test", value)
		}
		if list.Allows("other@example.test") {
			t.Errorf("%q allows other@example.test", value)
		}
	}
}

func TestAllowlistMalformed(t *testing.T) {
	// Each value holds a distinctive bad entry, which no error may repeat.
	cases := []struct{ name, value, secret string }{
		{"no at sign", "ok@example.test,hidden-entry-one", "hidden-entry-one"},
		{"empty entry in the middle", "ok@example.test,,other@example.test", ""},
		{"trailing comma", "ok@example.test,", ""},
		{"leading comma", ",ok@example.test", ""},
		{"only a comma", ",", ""},
		{"blank entry", "ok@example.test, ,other@example.test", ""},
		{"two at signs", "hidden-two@@example.test", "hidden-two@@example.test"},
		{"empty local part", "@hidden-three.test", "hidden-three"},
		{"empty domain", "hidden-four@", "hidden-four"},
		{"wildcard without domain", "*@", ""},
		{"wildcard inside local part", "hid*den-five@example.test", "hid*den-five"},
		{"space inside an entry", "hidden six@example.test", "hidden six"},
		{"bare star", "*", ""},
		{"wildcard domain", "ok@*", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := auth.ParseAllowlist(tc.value)
			if err == nil {
				t.Fatalf("ParseAllowlist(%q) succeeded, want an error", tc.value)
			}
			if tc.secret != "" && strings.Contains(err.Error(), tc.secret) {
				t.Errorf("the error repeats an entry: %q", err)
			}
		})
	}
}

func TestNormalizeEmail(t *testing.T) {
	cases := map[string]string{
		"alice@example.test":        "alice@example.test",
		"Alice@Example.TEST":        "alice@example.test",
		"  alice@example.test  ":    "alice@example.test",
		"\tALICE@EXAMPLE.TEST\n":    "alice@example.test",
		"":                          "",
		"   ":                       "",
		"Mixed.Case+Tag@Example.Te": "mixed.case+tag@example.te",
	}
	for in, want := range cases {
		if got := auth.NormalizeEmail(in); got != want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", in, got, want)
		}
		if again := auth.NormalizeEmail(auth.NormalizeEmail(in)); again != want {
			t.Errorf("NormalizeEmail is not idempotent for %q: %q", in, again)
		}
	}
}

func TestValidEmail(t *testing.T) {
	valid := []string{"a@b", "alice@example.test", "first.last+tag@sub.example.test"}
	for _, email := range valid {
		if !auth.ValidEmail(email) {
			t.Errorf("ValidEmail(%q) = false, want true", email)
		}
	}
	invalid := []string{
		"", "alice", "@example.test", "alice@", "@", "a@@b", "a@b@c",
		"a b@example.test", "alice@exam ple.test", " alice@example.test",
		"*@example.test", "alice@*", "*@*", "al*ice@example.test",
	}
	for _, email := range invalid {
		if auth.ValidEmail(email) {
			t.Errorf("ValidEmail(%q) = true, want false", email)
		}
	}
}
