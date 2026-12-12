//go:build integration

package api_test

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// An empty query, or one of whitespace alone, lists every user, newest first.
func TestAnEmptyQueryListsEveryUser(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	a, b, c := g.person("Ann"), g.person("Ben"), g.person("Cat")
	want := []int64{c.id, b.id, a.id, root.id}
	for _, q := range []string{"", " ", "  \t \n "} {
		if got := root.adminSearchIDs(q); !slices.Equal(got, want) {
			t.Errorf("query %q gave %v, want %v", q, got, want)
		}
	}
}

// A query matches the users whose name or email holds it, whatever the case,
// after its ends are trimmed; % and _ match only themselves.
func TestASearchMatchesNamesAndEmailsLiterally(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	smith := g.person("Alice Smith")
	under := g.person("alice_b")
	percent := g.person("Bob 100%")
	bobby := g.person("Bobby")
	all := []*gamer{root, smith, under, percent, bobby}
	// Each person signed in with person<their order>@example.test.
	idOfEmail := func(n string) int64 {
		return map[string]int64{"1": root.id, "2": smith.id, "3": under.id, "4": percent.id, "5": bobby.id}[n]
	}
	byID := func(ps ...*gamer) []int64 {
		ids := make([]int64, len(ps))
		for i, p := range ps {
			ids[i] = p.id
		}
		slices.Sort(ids)
		slices.Reverse(ids)
		return ids
	}
	for _, tc := range []struct {
		query string
		want  []int64
	}{
		{"ALICE", byID(smith, under)},
		{"alice", byID(smith, under)},
		{"  alice  ", byID(smith, under)},
		{"\talice\n", byID(smith, under)},
		{"ice sm", byID(smith)},
		{"alice_", byID(under)},
		{"_", byID(under)},
		{"100%", byID(percent)},
		{"%", byID(percent)},
		{"b%", nil},
		{"alice%", nil},
		{"bob", byID(percent, bobby)},
		{"person4@", []int64{idOfEmail("4")}},
		{"PERSON4@Example.TEST", []int64{idOfEmail("4")}},
		{"example.test", byID(all...)},
		{"zzz", nil},
	} {
		got := root.adminSearchIDs(tc.query)
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("query %q gave %v, want %v", tc.query, got, tc.want)
		}
	}
}

// A result holds the user's id, name, admin flag, email and creation time.
func TestASearchResultHoldsTheUsersDetails(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	before := time.Now().Add(-time.Minute)
	zed, email := g.personWithEmail("Zed Quux")
	boss, bossEmail := g.personWithEmail("Boss Qwerty")
	boss.makeAdmin()
	after := time.Now().Add(time.Minute)

	for _, tc := range []struct {
		query string
		who   *gamer
		email string
		admin bool
	}{
		{"zed quux", zed, email, false},
		{"boss qwerty", boss, bossEmail, true},
	} {
		pages := root.adminSearchAll(tc.query, 10)
		if len(pages) != 1 || len(pages[0]) != 1 {
			t.Fatalf("query %q gave pages %v, want one result", tc.query, pages)
		}
		u := pages[0][0]
		if u.GetUser().GetId() != tc.who.id || u.GetUser().GetDisplayName() != tc.who.name ||
			u.GetUser().GetAdmin() != tc.admin || u.GetEmail() != tc.email {
			t.Errorf("query %q gave %v, want id %d, name %q, admin %v, email %q",
				tc.query, u, tc.who.id, tc.who.name, tc.admin, tc.email)
		}
		if at := u.GetCreatedAt().AsTime(); u.GetCreatedAt() == nil || at.Before(before) || at.After(after) {
			t.Errorf("query %q: created at %v, want between %v and %v", tc.query, u.GetCreatedAt(), before, after)
		}
	}
}

// A page size must be 1 to 50, for the search and the audit log alike.
func TestAPageSizeOutOfRangeIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	for _, size := range []int32{-1, 0, 51, 1000} {
		_, err := root.adminSearch("", size, "")
		refused(t, err, wantInvalid("page_size"))
		_, err = root.adminAudit(size, "")
		refused(t, err, wantInvalid("page_size"))
	}
	for _, size := range []int32{1, 50} {
		if _, err := root.adminSearch("", size, ""); err != nil {
			t.Errorf("a search page of %d: %v", size, err)
		}
		if _, err := root.adminAudit(size, ""); err != nil {
			t.Errorf("an audit page of %d: %v", size, err)
		}
	}
}

// Following the tokens of five matches at a page size of two gives pages of
// 2, 2 and 1, the last with no token, and a user made between two pages
// neither repeats nor removes a result.
func TestSearchPagesFollowTheirTokens(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	var want []int64
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		want = append([]int64{g.person("Zed" + n).id}, want...)
	}
	g.person("Other")

	pages := root.adminSearchAll("zed", 2)
	var sizes []int
	var got []int64
	for _, p := range pages {
		sizes = append(sizes, len(p))
		got = append(got, idsOf(p)...)
	}
	if !slices.Equal(sizes, []int{2, 2, 1}) {
		t.Errorf("pages of %v, want [2 2 1]", sizes)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the pages hold %v, want %v", got, want)
	}

	// Exactly a page's worth of matches has no token; one more has.
	res, err := root.adminSearch("zed", 5, "")
	if err != nil || res.GetNextPageToken() != "" || len(res.GetUsers()) != 5 {
		t.Errorf("a page of five of five matches: %d users, token %q, err %v", len(res.GetUsers()), res.GetNextPageToken(), err)
	}
	res, err = root.adminSearch("zed", 4, "")
	if err != nil || res.GetNextPageToken() == "" || len(res.GetUsers()) != 4 {
		t.Errorf("a page of four of five matches: %d users, token %q, err %v", len(res.GetUsers()), res.GetNextPageToken(), err)
	}

	// A match made between two pages.
	first, err := root.adminSearch("zed", 2, "")
	if err != nil {
		t.Fatal(err)
	}
	g.person("Zed6")
	second, err := root.adminSearch("zed", 2, first.GetNextPageToken())
	if err != nil {
		t.Fatal(err)
	}
	third, err := root.adminSearch("zed", 2, second.GetNextPageToken())
	if err != nil {
		t.Fatal(err)
	}
	seen := slices.Concat(idsOf(first.GetUsers()), idsOf(second.GetUsers()), idsOf(third.GetUsers()))
	for _, id := range want {
		n := 0
		for _, s := range seen {
			if s == id {
				n++
			}
		}
		if n != 1 {
			t.Errorf("user %d is in the pages %d times, want once: %v", id, n, seen)
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(seen)))) != len(seen) {
		t.Errorf("a user is repeated in %v", seen)
	}
}

// A page token the server did not give is refused as an invalid cursor.
func TestAPageTokenTheServerDidNotGiveIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	want := failure{connect.CodeInvalidArgument, nommiev1.ErrorCode_ERROR_CODE_INVALID_CURSOR, nil}
	enc := base64.RawURLEncoding.EncodeToString
	for _, token := range []string{
		"not a token",
		"!!!!",
		enc([]byte("short")),
		enc(make([]byte, 7)),
		enc(make([]byte, 9)),
		enc(make([]byte, 16)),
		// Eight bytes, naming an id below 1: zero, minus one, the least.
		enc(make([]byte, 8)),
		enc([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}),
		enc([]byte{0x80, 0, 0, 0, 0, 0, 0, 0}),
	} {
		_, err := root.adminSearch("", 5, token)
		refused(t, err, want)
		_, err = root.adminAudit(5, token)
		refused(t, err, want)
	}
}

// A query over 100 characters once trimmed, or holding a control character, is
// refused; characters are counted, not bytes.
func TestAMalformedQueryIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	for _, q := range []string{
		strings.Repeat("a", 101),
		strings.Repeat("é", 101),
		strings.Repeat("日", 101),
		" " + strings.Repeat("a", 101) + " ",
		"a\x00b",
		"a\x01b",
		"a\x1bb",
		"a\x7fb",
	} {
		_, err := root.adminSearch(q, 5, "")
		refused(t, err, wantInvalid("query"))
	}
	for _, q := range []string{
		strings.Repeat("a", 100),
		strings.Repeat("é", 100),
		strings.Repeat("日", 100),
		"  " + strings.Repeat("a", 100) + "  ",
	} {
		if _, err := root.adminSearch(q, 5, ""); err != nil {
			t.Errorf("a query of 100 characters (%d bytes): %v", len(q), err)
		}
	}
}
