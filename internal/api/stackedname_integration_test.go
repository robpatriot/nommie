//go:build integration

package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// wantStacked is the refusal of a name for stacked marks: no parameters.
var wantStacked = failure{connect.CodeInvalidArgument, nommiev1.ErrorCode_ERROR_CODE_NAME_STACKED_MARKS, nil}

// Marks that join with no letter before them into one character.
const (
	threeMarks = "\u0336\u0336\u0336"
	fourMarks  = "\u0336\u0336\u0336\u0336"
)

func TestStackedMarksRefuseADisplayName(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	p := g.person("Keeper")
	for _, name := range []string{"Sam" + fourMarks, fourMarks + "Sam", "S" + fourMarks + "am"} {
		_, err := p.setName("  " + name + " ")
		refused(t, err, wantStacked)
		if got := p.me().GetUser().GetDisplayName(); got != "Keeper" {
			t.Fatalf("%+q refused, but the name is now %+q", name, got)
		}
	}
	name := "Sam" + threeMarks
	res, err := p.setName(name)
	if err != nil {
		t.Fatalf("three marks: %v", err)
	}
	if got := res.GetUser().GetDisplayName(); got != name {
		t.Errorf("stored %+q, want %+q", got, name)
	}
}

func TestStackedMarksRefuseAGamesName(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	id, _ := host.create("Old")
	before := host.game(id)
	games := countGamesOf(t, g)

	name := "Friday" + fourMarks
	_, err := g.rename(host, id, before.GetVersion(), name)
	refused(t, err, wantStacked)
	_, err = gcall(host, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: name})
	refused(t, err, wantStacked)
	host.unchanged(id, before)
	if got := countGamesOf(t, g); got != games {
		t.Errorf("a refused CreateGame left %d games, want %d", got, games)
	}

	fits := "Friday" + threeMarks
	g.mustRename(host, id, fits)
	if got := host.game(id).GetName(); got != fits {
		t.Errorf("renamed to %+q, want %+q", got, fits)
	}
	created, _ := host.create(fits)
	if got := host.game(created).GetName(); got != fits {
		t.Errorf("created as %+q, want %+q", got, fits)
	}
}

func TestLengthAndHiddenCharactersAreCheckedBeforeStackedMarks(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	p := g.person("Sam")
	id, v := p.create("Old")
	a := func(n int) string { return strings.Repeat("a", n) }

	// A display name has at most 20 characters.
	_, err := p.setName(a(17) + fourMarks)
	refused(t, err, wantInvalid("display_name"))
	_, err = p.setName(a(16) + fourMarks)
	refused(t, err, wantStacked)
	_, err = p.setName("a\u200b" + fourMarks)
	refused(t, err, wantHidden)

	// A game's name has at most 40.
	for _, c := range []struct {
		name string
		want failure
	}{
		{a(37) + fourMarks, wantInvalid("name")},
		{a(36) + fourMarks, wantStacked},
		{"a\u200b" + fourMarks, wantHidden},
	} {
		_, err = g.rename(p, id, v, c.name)
		refused(t, err, c.want)
		_, err = gcall(p, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: c.name})
		refused(t, err, c.want)
	}
}
