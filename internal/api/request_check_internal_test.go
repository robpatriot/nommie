package api

import (
	"errors"
	"testing"

	"github.com/robpatriot/nommie/internal/apierror"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// This file sits in the package because checkRequest is not exported, and no
// test outside it can reach the check without a signed-in session.

func requireField(t *testing.T, request any, wantField string) {
	t.Helper()
	err := checkRequest(request)
	if wantField == "" {
		if err != nil {
			t.Fatalf("the request %v was refused: %v", request, err)
		}
		return
	}
	var apiErr *apierror.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("the request %v: got %v, want a refusal for %q", request, err, wantField)
	}
	if apiErr.Code != nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR || apiErr.Params[FieldParam] != wantField {
		t.Fatalf("the request %v: got %v %v, want VALIDATION_ERROR for %q", request, apiErr.Code, apiErr.Params, wantField)
	}
}

// An enum that is a member of a oneof and is not the member set is not
// refused: choosing another member is choosing none of it.
func TestAnEnumMemberOfAOneofThatIsNotSetIsNotRefused(t *testing.T) {
	t.Parallel()
	for name, req := range map[string]*nommiev1.SetSettingRequest{
		"confirm_card_play": {Setting: &nommiev1.SetSettingRequest_ConfirmCardPlay{ConfirmCardPlay: true}},
		"confirm false":     {Setting: &nommiev1.SetSettingRequest_ConfirmCardPlay{ConfirmCardPlay: false}},
		"pause_ms":          {Setting: &nommiev1.SetSettingRequest_PauseMs{PauseMs: 1500}},
		"pause zero":        {Setting: &nommiev1.SetSettingRequest_PauseMs{PauseMs: 0}},
		"between tricks":    {Setting: &nommiev1.SetSettingRequest_PauseBetweenTricks{PauseBetweenTricks: false}},
		"at round end":      {Setting: &nommiev1.SetSettingRequest_PauseAtRoundEnd{PauseAtRoundEnd: true}},
		"no member at all":  {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			requireField(t, req, "")
		})
	}
}

// An enum that is the member set is checked as any other enum is.
func TestAnEnumThatIsTheMemberSetIsChecked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		req   *nommiev1.SetSettingRequest
		field string // "" if accepted
	}{
		{"colour scheme set", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ColourScheme{ColourScheme: nommiev1.ColourScheme_COLOUR_SCHEME_DARK}}, ""},
		{"theme set", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Theme{Theme: nommiev1.Theme_THEME_OLDTIME}}, ""},
		{"locale set", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Locale{Locale: nommiev1.Locale_LOCALE_IT_IT}}, ""},
		{"colour scheme unspecified", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ColourScheme{ColourScheme: nommiev1.ColourScheme_COLOUR_SCHEME_UNSPECIFIED}}, "colour_scheme"},
		{"theme unspecified", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Theme{Theme: nommiev1.Theme_THEME_UNSPECIFIED}}, "theme"},
		{"locale unspecified", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Locale{Locale: nommiev1.Locale_LOCALE_UNSPECIFIED}}, "locale"},
		{"colour scheme undefined", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ColourScheme{ColourScheme: 99}}, "colour_scheme"},
		{"theme undefined", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Theme{Theme: 99}}, "theme"},
		{"locale undefined", &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Locale{Locale: -1}}, "locale"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireField(t, tc.req, tc.field)
		})
	}
}

// Enums outside a oneof are checked as before.
func TestEnumsOutsideAOneofAreStillChecked(t *testing.T) {
	t.Parallel()
	requireField(t, &nommiev1.PlayCardRequest{GameId: 1, Version: 1}, "card.rank")
	requireField(t, &nommiev1.PlayCardRequest{GameId: 1, Version: 1, Card: &nommiev1.Card{}}, "card.rank")
	requireField(t, &nommiev1.PlayCardRequest{GameId: 1, Version: 1, Card: &nommiev1.Card{
		Rank: firstRank(),
	}}, "card.suit")
	requireField(t, &nommiev1.PlayCardRequest{GameId: 1, Version: 1, Card: &nommiev1.Card{
		Rank: firstRank(), Suit: firstSuit(),
	}}, "")
}

func firstRank() nommiev1.Rank {
	return nommiev1.Rank(nommiev1.Rank(0).Descriptor().Values().Get(1).Number())
}

func firstSuit() nommiev1.Suit {
	return nommiev1.Suit(nommiev1.Suit(0).Descriptor().Values().Get(1).Number())
}
