//go:build integration

package api_test

import (
	"testing"

	"connectrpc.com/connect"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// wantHidden is the refusal of a name for a hidden character: no parameters.
var wantHidden = failure{connect.CodeInvalidArgument, nommiev1.ErrorCode_ERROR_CODE_NAME_HIDDEN_CHARACTER, nil}

// hiddenNames are names with one hidden character of each kind, none of them
// whitespace that is tidied away.
var hiddenNames = []struct{ what, name string }{
	{"a control character", "Sa\x07m"},
	{"a direction override", "Sa\u202em"},
	{"a direction mark at the end", "Sam\u200f"},
	{"an isolate", "Sa\u2066m"},
	{"a zero-width space", "Sa\u200bm"},
	{"a byte order mark at the start", "\ufeffSam"},
	{"a joiner in a word", "Sa\u200dm"},
	{"a non-joiner in a word", "Sa\u200cm"},
	{"a soft hyphen", "Sa\u00adm"},
	{"a blank letter alone", "\u3164"},
	{"a blank Braille pattern alone", "\u2800"},
	{"a variation selector after a letter", "Sam\ufe0f"},
	{"a tag character", "Sam\U000e0041"},
	{"the flag of Wales", "\U0001f3f4\U000e0067\U000e0062\U000e0077\U000e006c\U000e0073\U000e007f"},
}

const rainbowName = "Sam \U0001f3f3\ufe0f\u200d\U0001f308 1\ufe0f\u20e3"

func TestAHiddenCharacterRefusesADisplayName(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	p := g.person("Keeper")
	for _, c := range hiddenNames {
		t.Log(c.what)
		_, err := p.setName("  " + c.name + "\t\n")
		refused(t, err, wantHidden)
		if got := p.me().GetUser().GetDisplayName(); got != "Keeper" {
			t.Fatalf("%s: refused, but the name is now %q", c.what, got)
		}
	}
	res, err := p.setName(rainbowName)
	if err != nil {
		t.Fatalf("a name with emoji: %v", err)
	}
	if got := res.GetUser().GetDisplayName(); got != rainbowName {
		t.Errorf("stored %+q, want %+q", got, rainbowName)
	}
	if got := p.me().GetUser().GetDisplayName(); got != rainbowName {
		t.Errorf("GetMe answers %+q, want %+q", got, rainbowName)
	}
}

// The game service refuses the name; the API gives each reason a code of its
// own, for a new game and for a rename.
func TestAGamesNameIsRefusedWithTheReasonsCode(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	id, _ := host.create("Old")
	before := host.game(id)
	for name, want := range map[string]failure{"Sa\u202em": wantHidden, "Friday" + fourMarks: wantStacked} {
		_, err := g.rename(host, id, before.GetVersion(), name)
		refused(t, err, want)
		_, err = gcall(host, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: name})
		refused(t, err, want)
	}
	host.unchanged(id, before)
}
