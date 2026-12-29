//go:build integration

package api_test

import (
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
