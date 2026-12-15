//go:build integration

package api_test

import (
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/ai"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// Any signed-in caller, in no game, is given the entries of ai.Offered() in
// the same order, each with its label, name and difficulties, strongest first.
func TestListAIPlayersGivesTheOfferedListToASignedInCaller(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	for _, p := range []*gamer{g.person("Hana"), g.person("Bo")} {
		res := gok(p, g.client.ListAIPlayers, &nommiev1.ListAIPlayersRequest{})

		want := ai.Offered()
		if len(want) == 0 {
			t.Fatal("ai offers nothing")
		}
		got := res.GetOfferedAi()
		if len(got) != len(want) {
			t.Fatalf("%s sees %d offers, want %d", p.name, len(got), len(want))
		}
		wire := map[string]nommiev1.AiDifficulty{
			ai.Strong: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG,
			ai.Medium: nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM,
			ai.Weak:   nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK,
		}
		for i, w := range want {
			o := got[i]
			if o.GetPersonality() != w.Personality || o.GetName() != w.Name || len(o.GetDifficulties()) != len(w.Difficulties) {
				t.Errorf("%s: offer %d is %v, want %+v", p.name, i, o, w)
				continue
			}
			for j, d := range w.Difficulties {
				if o.GetDifficulties()[j] != wire[d] {
					t.Errorf("%s: offer %d difficulty %d is %v, want %v", p.name, i, j, o.GetDifficulties()[j], wire[d])
				}
			}
		}
	}
}

// The list is the same as the one a pregame snapshot carries.
func TestListAIPlayersMatchesAPregamesOfferedList(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id, _ := host.create("table")

	fromPregame := pregameOf(t, host.game(id)).GetOfferedAi()
	fromCall := gok(host, g.client.ListAIPlayers, &nommiev1.ListAIPlayersRequest{}).GetOfferedAi()
	if len(fromPregame) != len(fromCall) {
		t.Fatalf("the call lists %d, the pregame %d", len(fromCall), len(fromPregame))
	}
	for i := range fromCall {
		if fromCall[i].String() != fromPregame[i].String() {
			t.Errorf("offer %d: call %v, pregame %v", i, fromCall[i], fromPregame[i])
		}
	}
}

// A caller who is not signed in is refused with UNAUTHENTICATED.
func TestListAIPlayersRefusesACallerWhoIsNotSignedIn(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	_, err := g.client.ListAIPlayers(t.Context(), connect.NewRequest(&nommiev1.ListAIPlayersRequest{}))
	if err == nil {
		t.Fatal("the call succeeded with no session")
	}
	if code := connect.CodeOf(err); code != connect.CodeUnauthenticated {
		t.Errorf("code %v, want unauthenticated: %v", code, err)
	}
}
