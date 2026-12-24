//go:build integration

package api_test

import (
	"strings"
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

func TestAHiddenCharacterRefusesAGamesName(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	id, _ := host.create("Old")
	before := host.game(id)
	games := countGamesOf(t, g)
	names := append([]struct{ what, name string }{
		{"a tab inside", "Fri\tday"},
		{"a newline inside", "Fri\nday"},
		{"a line separator inside", "Fri\u2028day"},
		{"a paragraph separator inside", "Fri\u2029day"},
	}, hiddenNames...)
	for _, c := range names {
		t.Log(c.what)
		_, err := g.rename(host, id, before.GetVersion(), " "+c.name+" ")
		refused(t, err, wantHidden)
		_, err = gcall(host, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: c.name})
		refused(t, err, wantHidden)
	}
	host.unchanged(id, before)
	if got := countGamesOf(t, g); got != games {
		t.Errorf("refused CreateGame calls left %d games, want %d", got, games)
	}

	g.mustRename(host, id, rainbowName)
	if got := host.game(id).GetName(); got != rainbowName {
		t.Errorf("renamed to %+q, want %+q", got, rainbowName)
	}
	created, _ := host.create(rainbowName)
	if got := host.game(created).GetName(); got != rainbowName {
		t.Errorf("created as %+q, want %+q", got, rainbowName)
	}
}

func TestLengthIsCheckedBeforeHiddenCharacters(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	p := g.person("Sam")
	id, v := p.create("Old")

	_, err := p.setName(strings.Repeat("a", 20) + "\u200b")
	refused(t, err, wantInvalid("display_name"))
	_, err = p.setName(strings.Repeat("a", 19) + "\u200b")
	refused(t, err, wantHidden)

	long, fits := strings.Repeat("a", 40)+"\u200b", strings.Repeat("a", 39)+"\u200b"
	_, err = g.rename(p, id, v, long)
	refused(t, err, wantInvalid("name"))
	_, err = gcall(p, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: long})
	refused(t, err, wantInvalid("name"))
	_, err = g.rename(p, id, v, fits)
	refused(t, err, wantHidden)
	_, err = gcall(p, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: fits})
	refused(t, err, wantHidden)
}
