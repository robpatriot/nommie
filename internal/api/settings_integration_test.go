//go:build integration

package api_test

import (
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
)

// ---- helpers ----

// users returns a client of the user service on the env's server.
func (g *gameEnv) users() nommiev1connect.UserServiceClient {
	g.t.Helper()
	hc := &http.Client{}
	g.t.Cleanup(hc.CloseIdleConnections)
	return nommiev1connect.NewUserServiceClient(hc, g.base, compatible())
}

// me returns what GetMe answers the person.
func (p *gamer) me() *nommiev1.GetMeResponse {
	p.g.t.Helper()
	return gok(p, p.g.users().GetMe, &nommiev1.GetMeRequest{})
}

// settings returns the settings GetMe answers the person.
func (p *gamer) settings() *nommiev1.Settings {
	p.g.t.Helper()
	return p.me().GetSettings()
}

// setSetting makes the change and returns the call's own error.
func (p *gamer) setSetting(req *nommiev1.SetSettingRequest) (*nommiev1.SetSettingResponse, error) {
	p.g.t.Helper()
	return gcall(p, p.g.users().SetSetting, req)
}

// mustSet makes the change and requires it to succeed.
func (p *gamer) mustSet(req *nommiev1.SetSettingRequest) *nommiev1.Settings {
	p.g.t.Helper()
	return gok(p, p.g.users().SetSetting, req).GetSettings()
}

func (p *gamer) setName(name string) (*nommiev1.SetDisplayNameResponse, error) {
	p.g.t.Helper()
	return gcall(p, p.g.users().SetDisplayName, &nommiev1.SetDisplayNameRequest{DisplayName: name})
}

// requireSettings requires the settings to equal the want.
func requireSettings(t *testing.T, what string, got, want *nommiev1.Settings) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("%s: the settings are %v, want %v", what, got, want)
	}
}

// settingsOf returns the defaults of the plan's table, changed by each of the
// changes.
func settingsOf(changes ...func(*nommiev1.Settings)) *nommiev1.Settings {
	s := &nommiev1.Settings{
		ColourScheme:       nommiev1.ColourScheme_COLOUR_SCHEME_SYSTEM,
		Theme:              nommiev1.Theme_THEME_STANDARD,
		Locale:             nommiev1.Locale_LOCALE_BROWSER,
		ConfirmCardPlay:    true,
		PauseMs:            2000,
		PauseBetweenTricks: true,
		PauseAtRoundEnd:    true,
	}
	for _, c := range changes {
		c(s)
	}
	return s
}

// settingCase is one of the seven settings, with two values that are neither
// each other nor (but for the booleans' second) the default.
type settingCase struct {
	name string
	// a and b are requests that set the first and the second value; setA and
	// setB apply the same to the settings that are expected.
	a, b       *nommiev1.SetSettingRequest
	setA, setB func(*nommiev1.Settings)
}

func settingCases() []settingCase {
	return []settingCase{
		{
			name: "colour_scheme",
			a:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ColourScheme{ColourScheme: nommiev1.ColourScheme_COLOUR_SCHEME_DARK}},
			b:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ColourScheme{ColourScheme: nommiev1.ColourScheme_COLOUR_SCHEME_LIGHT}},
			setA: func(s *nommiev1.Settings) { s.ColourScheme = nommiev1.ColourScheme_COLOUR_SCHEME_DARK },
			setB: func(s *nommiev1.Settings) { s.ColourScheme = nommiev1.ColourScheme_COLOUR_SCHEME_LIGHT },
		},
		{
			name: "theme",
			a:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Theme{Theme: nommiev1.Theme_THEME_HIGH_ROLLER}},
			b:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Theme{Theme: nommiev1.Theme_THEME_OLDTIME}},
			setA: func(s *nommiev1.Settings) { s.Theme = nommiev1.Theme_THEME_HIGH_ROLLER },
			setB: func(s *nommiev1.Settings) { s.Theme = nommiev1.Theme_THEME_OLDTIME },
		},
		{
			name: "locale",
			a:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Locale{Locale: nommiev1.Locale_LOCALE_FR_FR}},
			b:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Locale{Locale: nommiev1.Locale_LOCALE_IT_IT}},
			setA: func(s *nommiev1.Settings) { s.Locale = nommiev1.Locale_LOCALE_FR_FR },
			setB: func(s *nommiev1.Settings) { s.Locale = nommiev1.Locale_LOCALE_IT_IT },
		},
		{
			name: "confirm_card_play",
			a:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ConfirmCardPlay{ConfirmCardPlay: false}},
			b:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ConfirmCardPlay{ConfirmCardPlay: true}},
			setA: func(s *nommiev1.Settings) { s.ConfirmCardPlay = false },
			setB: func(s *nommiev1.Settings) { s.ConfirmCardPlay = true },
		},
		{
			name: "pause_ms",
			a:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseMs{PauseMs: 500}},
			b:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseMs{PauseMs: 7500}},
			setA: func(s *nommiev1.Settings) { s.PauseMs = 500 },
			setB: func(s *nommiev1.Settings) { s.PauseMs = 7500 },
		},
		{
			name: "pause_between_tricks",
			a:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseBetweenTricks{PauseBetweenTricks: false}},
			b:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseBetweenTricks{PauseBetweenTricks: true}},
			setA: func(s *nommiev1.Settings) { s.PauseBetweenTricks = false },
			setB: func(s *nommiev1.Settings) { s.PauseBetweenTricks = true },
		},
		{
			name: "pause_at_round_end",
			a:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseAtRoundEnd{PauseAtRoundEnd: false}},
			b:    &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseAtRoundEnd{PauseAtRoundEnd: true}},
			setA: func(s *nommiev1.Settings) { s.PauseAtRoundEnd = false },
			setB: func(s *nommiev1.Settings) { s.PauseAtRoundEnd = true },
		},
	}
}

func pauseReq(ms int32) *nommiev1.SetSettingRequest {
	return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseMs{PauseMs: ms}}
}

// everyA sets every setting to its first value, one call each, and returns the
// settings that stand.
func everyA(p *gamer) *nommiev1.Settings {
	p.g.t.Helper()
	want := settingsOf()
	for _, c := range settingCases() {
		c.setA(want)
		requireSettings(p.g.t, "setting "+c.name, p.mustSet(c.a), want)
	}
	return want
}

// ---- the settings and their defaults ----

// 1, 2
func TestAPersonWhoChangedNothingHasTheDefaultSettings(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	res := p.me()
	if res.GetSettings() == nil {
		t.Fatal("GetMe answers no settings")
	}
	requireSettings(t, "a new person", res.GetSettings(), settingsOf())
	if res.GetUser().GetId() != p.id || res.GetUser().GetDisplayName() != "Pia" {
		t.Errorf("GetMe answers the user %v beside the settings", res.GetUser())
	}
}

// ---- changing a setting ----

// 3: one setting named, all seven answered, and the same from GetMe after.
func TestSetSettingAnswersAllSevenSettings(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	want := settingsOf()
	for _, c := range settingCases() {
		c.setA(want)
		got := p.mustSet(c.a)
		requireSettings(t, "the answer to "+c.name, got, want)
		requireSettings(t, "GetMe after "+c.name, p.settings(), want)
	}
}

// 4: each of the seven, changed with the other six held at values that are not
// the defaults, leaves the other six as they were.
func TestChangingOneSettingLeavesTheOtherSixAlone(t *testing.T) {
	t.Parallel()
	for _, c := range settingCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newGameEnv(t)
			p := e.person("Pia")
			base := everyA(p)
			want := proto.Clone(base).(*nommiev1.Settings)
			c.setB(want)
			requireSettings(t, "the answer", p.mustSet(c.b), want)
			requireSettings(t, "GetMe", p.settings(), want)
		})
	}
}

// 5
func TestOnePersonsChangeAltersNothingOfAnothers(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	a, b := e.person("Ann"), e.person("Bo")
	everyA(a)
	if _, err := a.setName("Annie"); err != nil {
		t.Fatal(err)
	}
	requireSettings(t, "Bo's", b.settings(), settingsOf())
	if got := b.me().GetUser().GetDisplayName(); got != "Bo" {
		t.Errorf("Bo's name is %q after Ann's change", got)
	}
	// And the other way: Bo changing leaves Ann's as they stand.
	want := settingsOf()
	for _, c := range settingCases() {
		c.setA(want)
	}
	b.mustSet(pauseReq(9000))
	requireSettings(t, "Ann's", a.settings(), want)
}

// 6
func TestSettingAValueToWhatItIsSucceedsUnchanged(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	want := settingsOf()
	for _, c := range settingCases() {
		// To the default it already holds.
		requireSettings(t, c.name+" to its default", p.mustSet(settingRequestOf(c.name, settingsOf())), want)
		c.setA(want)
		p.mustSet(c.a)
		requireSettings(t, c.name+" to what it was", p.mustSet(c.a), want)
	}
	requireSettings(t, "GetMe", p.settings(), want)
}

// settingRequestOf returns the request that sets the named setting to the
// value it has in s.
func settingRequestOf(name string, s *nommiev1.Settings) *nommiev1.SetSettingRequest {
	switch name {
	case "colour_scheme":
		return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ColourScheme{ColourScheme: s.GetColourScheme()}}
	case "theme":
		return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Theme{Theme: s.GetTheme()}}
	case "locale":
		return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Locale{Locale: s.GetLocale()}}
	case "confirm_card_play":
		return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ConfirmCardPlay{ConfirmCardPlay: s.GetConfirmCardPlay()}}
	case "pause_ms":
		return pauseReq(s.GetPauseMs())
	case "pause_between_tricks":
		return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseBetweenTricks{PauseBetweenTricks: s.GetPauseBetweenTricks()}}
	case "pause_at_round_end":
		return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_PauseAtRoundEnd{PauseAtRoundEnd: s.GetPauseAtRoundEnd()}}
	}
	panic("no setting " + name)
}

// 7
func TestThePauseHasItsLimits(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")

	for _, ms := range []int32{0, 10000} {
		got := p.mustSet(pauseReq(ms))
		requireSettings(t, "an accepted pause", got, settingsOf(func(s *nommiev1.Settings) { s.PauseMs = ms }))
	}

	p.mustSet(pauseReq(1500))
	for _, ms := range []int32{-1, 10001} {
		_, err := p.setSetting(pauseReq(ms))
		refused(t, err, wantInvalid("pause_ms"))
		requireSettings(t, "after a refused pause", p.settings(), settingsOf(func(s *nommiev1.Settings) { s.PauseMs = 1500 }))
	}
}

// 8
func TestARequestNamingNoSettingIsRefused(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	everyA(p)
	before := p.settings()
	_, err := p.setSetting(&nommiev1.SetSettingRequest{})
	refused(t, err, wantInvalid("setting"))
	requireSettings(t, "after the refusal", p.settings(), before)
}

// 9
func TestAnEnumLeftUnspecifiedOrUndefinedIsRefused(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	everyA(p)
	before := p.settings()

	cases := []struct {
		field string
		req   func(n int32) *nommiev1.SetSettingRequest
	}{
		{"colour_scheme", func(n int32) *nommiev1.SetSettingRequest {
			return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_ColourScheme{ColourScheme: nommiev1.ColourScheme(n)}}
		}},
		{"theme", func(n int32) *nommiev1.SetSettingRequest {
			return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Theme{Theme: nommiev1.Theme(n)}}
		}},
		{"locale", func(n int32) *nommiev1.SetSettingRequest {
			return &nommiev1.SetSettingRequest{Setting: &nommiev1.SetSettingRequest_Locale{Locale: nommiev1.Locale(n)}}
		}},
	}
	for _, c := range cases {
		for _, n := range []int32{0, 99} {
			_, err := p.setSetting(c.req(n))
			refused(t, err, wantInvalid(c.field))
			requireSettings(t, c.field+" refused", p.settings(), before)
		}
	}
}

// 10
func TestSettingsCallsWithoutASessionAreUnauthenticated(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	client := e.users()
	_, err := client.SetSetting(t.Context(), connect.NewRequest(pauseReq(1000)))
	refused(t, err, wantUnauthenticated)
	_, err = client.SetDisplayName(t.Context(), connect.NewRequest(&nommiev1.SetDisplayNameRequest{DisplayName: "Nobody"}))
	refused(t, err, wantUnauthenticated)

	// A session that does not exist.
	req := connect.NewRequest(pauseReq(1000))
	req.Header().Set("Cookie", sessionCookie+"=not-a-session")
	_, err = client.SetSetting(t.Context(), req)
	refused(t, err, wantUnauthenticated)
}

// ---- changing the display name ----

// 11
func TestTheDisplayNameIsStoredTidied(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	for _, c := range []struct{ in, want string }{
		{"  Sam   Smith ", "Sam Smith"},
		{"Plain", "Plain"},
		{"\tA \n\n B\t", "A B"},
	} {
		res, err := p.setName(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got := res.GetUser(); got.GetDisplayName() != c.want || got.GetId() != p.id || got.GetAdmin() {
			t.Errorf("%q: answered %v, want id %d name %q, not admin", c.in, got, p.id, c.want)
		}
		if got := p.me().GetUser().GetDisplayName(); got != c.want {
			t.Errorf("%q: GetMe answers %q, want %q", c.in, got, c.want)
		}
	}
}

// 12
func TestTheDisplayNameHasALimitOfTwentyCharacters(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")

	accepted := []struct{ what, in, want string }{
		{"20 ASCII characters", strings.Repeat("a", 20), strings.Repeat("a", 20)},
		{"20 two-byte characters", strings.Repeat("é", 20), strings.Repeat("é", 20)},
		{"20 three-byte characters", strings.Repeat("日", 20), strings.Repeat("日", 20)},
		{"20 four-byte characters", strings.Repeat("😀", 20), strings.Repeat("😀", 20)},
		{"20 characters among spaces at its ends", "  " + strings.Repeat("b", 20) + "  ", strings.Repeat("b", 20)},
		{"more than 20 before the whitespace is tidied", "aaaaaaaaa" + strings.Repeat(" ", 8) + "bbbbbbbbbb", "aaaaaaaaa bbbbbbbbbb"},
	}
	for _, c := range accepted {
		res, err := p.setName(c.in)
		if err != nil {
			t.Errorf("%s: refused: %v", c.what, err)
			continue
		}
		if got := res.GetUser().GetDisplayName(); got != c.want {
			t.Errorf("%s: stored %q, want %q", c.what, got, c.want)
		}
	}

	if _, err := p.setName("Keeper"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ what, in string }{
		{"21 ASCII characters", strings.Repeat("a", 21)},
		{"21 two-byte characters", strings.Repeat("é", 21)},
		{"21 three-byte characters", strings.Repeat("日", 21)},
		{"21 characters after tidying", "aaaaaaaaaa  bbbbbbbbbb"},
	} {
		_, err := p.setName(c.in)
		refused(t, err, wantInvalid("display_name"))
		if got := p.me().GetUser().GetDisplayName(); got != "Keeper" {
			t.Errorf("%s: refused, but the name is now %q", c.what, got)
		}
	}
}

// 13
func TestAnEmptyDisplayNameIsRefused(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	for _, in := range []string{"", " ", "   ", "\t\n  \t"} {
		_, err := p.setName(in)
		refused(t, err, wantInvalid("display_name"))
	}
	if got := p.me().GetUser().GetDisplayName(); got != "Pia" {
		t.Errorf("the name is %q after refusals, want Pia", got)
	}
}

// A name holding a control character (category Cc) is refused, and nothing is
// stored.
func TestADisplayNameHoldingAControlCharacterIsRefused(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	if _, err := p.setName("Keeper"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ what, in string }{
		{"NUL alone", "\x00"},
		{"NUL inside", "Sa\x00m"},
		{"NUL at the start", "\x00Sam"},
		{"NUL at the end", "Sam\x00"},
		{"U+0001", "Sa\x01m"},
		{"BEL inside", "Sa\x07m"},
		{"BEL alone", "\x07"},
		{"ESC", "Sa\x1bm"},
		{"DEL inside", "Sa\x7fm"},
		{"DEL at the end", "Sam\x7f"},
		{"C1 control U+0090", "Sa\u0090m"},
		{"control character among spaces", "  Sa\x07m  "},
		{"control character beside a tidied tab", "S\ta\x07m"},
	} {
		_, err := p.setName(c.in)
		refused(t, err, wantInvalid("display_name"))
		if got := p.me().GetUser().GetDisplayName(); got != "Keeper" {
			t.Errorf("%s: refused, but the name is now %q", c.what, got)
		}
	}
}

// The check follows the tidying of whitespace: a tab or newline inside a name
// becomes a space, so the name is accepted; a name without a control character
// is accepted as before.
func TestATabOrNewlineInADisplayNameIsTidiedNotRefused(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Pia")
	for _, c := range []struct{ what, in, want string }{
		{"a tab inside", "Sam\tSmith", "Sam Smith"},
		{"a newline inside", "Sam\nSmith", "Sam Smith"},
		{"tabs and newlines at the ends", "\t\nSam\n\t", "Sam"},
		{"no control character", "Zoë 日本 😀", "Zoë 日本 😀"},
	} {
		res, err := p.setName(c.in)
		if err != nil {
			t.Errorf("%s: refused: %v", c.what, err)
			continue
		}
		if got := res.GetUser().GetDisplayName(); got != c.want {
			t.Errorf("%s: answered %q, want %q", c.what, got, c.want)
		}
		if got := p.me().GetUser().GetDisplayName(); got != c.want {
			t.Errorf("%s: GetMe answers %q, want %q", c.what, got, c.want)
		}
	}
}

// 14
func TestTwoPeopleMayHoldTheSameDisplayName(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	a, b := e.person("Ann"), e.person("Bo")
	for _, p := range []*gamer{a, b} {
		if _, err := p.setName("Twin"); err != nil {
			t.Fatalf("%s: %v", p.name, err)
		}
	}
	for _, p := range []*gamer{a, b} {
		if got := p.me().GetUser().GetDisplayName(); got != "Twin" {
			t.Errorf("%s: the name is %q, want Twin", p.name, got)
		}
	}
}

// 15
func TestSigningInAgainKeepsTheChangedName(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	token, user := e.acc.signIn("sub-renamed", "renamed@example.test", "Provider Name")
	p := &gamer{g: e, id: int64(user.ID), name: "Provider Name", token: token}
	if _, err := p.setName("My Own Name"); err != nil {
		t.Fatal(err)
	}

	again, same := e.acc.signIn("sub-renamed", "renamed@example.test", "Provider Name Changed")
	if same.ID != user.ID {
		t.Fatalf("signing in again made user %d, want %d", same.ID, user.ID)
	}
	q := &gamer{g: e, id: int64(same.ID), name: "again", token: again}
	if got := q.me().GetUser().GetDisplayName(); got != "My Own Name" {
		t.Errorf("after signing in again GetMe answers %q, want the changed name", got)
	}
	// The earlier session too.
	if got := p.me().GetUser().GetDisplayName(); got != "My Own Name" {
		t.Errorf("the earlier session reads %q, want the changed name", got)
	}
}

// 16
func TestAChangeOfDisplayNameMovesNoGamesVersion(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	host, guest := e.person("Hana"), e.person("Gus")
	id, _ := host.create("table")
	join(guest, id)

	seatName := func(s *nommiev1.GameSnapshot, user int64) string {
		for _, seat := range s.GetPregame().GetSeats() {
			if h := seat.GetOccupant().GetHuman(); h.GetUserId() == user {
				return h.GetDisplayName()
			}
		}
		return "<not seated>"
	}
	before := guest.game(id)
	if got := seatName(before, host.id); got != "Hana" {
		t.Fatalf("the host's seat is named %q before, want Hana", got)
	}

	if _, err := host.setName("Hanna  Two"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*gamer{host, guest} {
		after := p.game(id)
		if after.GetVersion() != before.GetVersion() {
			t.Errorf("%s: the version moved from %d to %d", p.name, before.GetVersion(), after.GetVersion())
		}
		if got := seatName(after, host.id); got != "Hanna Two" {
			t.Errorf("%s: the host's seat is named %q, want the new name", p.name, got)
		}
	}
}

// 17
func TestADefaultGameNameKeepsTheHostsNameAtCreation(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	host := e.person("Sam")
	res := gok(host, e.client.CreateGame, &nommiev1.CreateGameRequest{})
	id := res.GetGameId()
	if got := host.game(id).GetName(); got != "Sam's game" {
		t.Fatalf("the game is named %q, want Sam's game", got)
	}
	if _, err := host.setName("Samuel"); err != nil {
		t.Fatal(err)
	}
	if got := host.game(id).GetName(); got != "Sam's game" {
		t.Errorf("after the host's change of name the game is named %q, want Sam's game", got)
	}
}

// ---- announcements ----

// A change of setting names the caller and not the lobby; a change of display
// name names the caller and wakes the lobby.
func TestAChangeIsAnnouncedNamingTheCaller(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	a, b := g.person("Ann"), g.person("Bo")
	notifier.takeUsers()

	a.mustSet(pauseReq(1234))
	got := notifier.takeUsers()
	if len(got) != 1 || got[0].user != a.id || got[0].lobby {
		t.Errorf("a change of setting announced %v, want one naming Ann, not the lobby", got)
	}

	if _, err := b.setName("Robert"); err != nil {
		t.Fatal(err)
	}
	got = notifier.takeUsers()
	if len(got) != 1 || got[0].user != b.id || !got[0].lobby {
		t.Errorf("a change of name announced %v, want one naming Bo, with the lobby", got)
	}
}

// ---- the user stream ----

// nextAccount returns the next account, passing over heartbeats; a list is a
// failure.
func (w *userWatcher) nextAccount() *nommiev1.Account {
	w.t.Helper()
	for {
		m := w.next()
		switch {
		case m.GetAccount() != nil:
			return m.GetAccount()
		case m.GetHeartbeat() != nil:
		default:
			w.t.Fatalf("%s: an account was due, got %v", w.name, m)
		}
	}
}

// accountWhere reads accounts until one satisfies ok. Changes made close
// together may be read together, so an account between them may be skipped.
func (w *userWatcher) accountWhere(ok func(*nommiev1.Account) bool) *nommiev1.Account {
	w.t.Helper()
	for {
		if a := w.nextAccount(); ok(a) {
			return a
		}
	}
}

// opened opens the streams, one for each client, and takes each one's account
// and list.
func openedStreams(e *streamEnv, p *gamer, on ...*gameEnv) []*userWatcher {
	e.t.Helper()
	var out []*userWatcher
	for _, g := range on {
		w := g.watchUser(p, "")
		w.requireList()
		out = append(out, w)
	}
	return out
}

// 18, 19
func TestAUserStreamOpensWithTheAccountWhateverTokenIsSent(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	p := e.person("Pia")
	p.mustSet(settingCases()[1].a)
	want := p.me()
	token := e.watchUser(p, "").requireList().GetToken()

	for _, c := range []struct {
		what, last string
		heartbeat  bool
	}{
		{"no token", "", false},
		{"the current token", token, true},
		{"a stale token", "stale", false},
		{"a token naming no list", "not-a-token", false},
	} {
		w := e.watchUserRaw(p.name, p.token, c.last)
		first := w.next()
		acc := first.GetAccount()
		if acc == nil {
			t.Fatalf("%s: the first message is %v, want the account", c.what, first)
		}
		if !proto.Equal(acc.GetUser(), want.GetUser()) {
			t.Errorf("%s: the account's user is %v, want %v", c.what, acc.GetUser(), want.GetUser())
		}
		requireSettings(t, c.what, acc.GetSettings(), want.GetSettings())

		second := w.next()
		if c.heartbeat {
			if hb := second.GetHeartbeat(); hb == nil || hb.GetToken() != token {
				t.Errorf("%s: the second message is %v, want a heartbeat of %q", c.what, second, token)
			}
		} else if list := second.GetWaitingGames(); list == nil || list.GetToken() != token {
			t.Errorf("%s: the second message is %v, want the list of token %q", c.what, second, token)
		}
	}
}

// 20: a change of setting, made through another server process, reaches each
// of the caller's open streams on both.
func TestAChangeOfSettingReachesEveryOpenStream(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	other := e.elsewhere()
	p := e.person("Pia")
	across := p.through(other)
	streams := openedStreams(e, p, e.gameEnv, e.gameEnv, other)

	want := settingsOf()
	for i, c := range settingCases() {
		c.setA(want)
		// Through the other server, then through the first.
		caller := across
		if i%2 == 1 {
			caller = p
		}
		caller.mustSet(c.a)
		for n, w := range streams {
			acc := w.accountWhere(func(a *nommiev1.Account) bool { return proto.Equal(a.GetSettings(), want) })
			if acc.GetUser().GetId() != p.id || acc.GetUser().GetDisplayName() != "Pia" {
				t.Errorf("stream %d after %s: the account's user is %v", n, c.name, acc.GetUser())
			}
		}
	}
}

// 21
func TestAChangeOfDisplayNameReachesEveryOpenStream(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	other := e.elsewhere()
	p := e.person("Pia")
	across := p.through(other)
	p.mustSet(settingCases()[0].a)
	streams := openedStreams(e, p, e.gameEnv, other, other)

	if _, err := across.setName("  New   Name "); err != nil {
		t.Fatal(err)
	}
	for n, w := range streams {
		acc := w.accountWhere(func(a *nommiev1.Account) bool { return a.GetUser().GetDisplayName() == "New Name" })
		if acc.GetUser().GetId() != p.id {
			t.Errorf("stream %d: the account's user is %v", n, acc.GetUser())
		}
		requireSettings(t, "the account's settings", acc.GetSettings(), settingsOf(settingCases()[0].setA))
	}
}

// 22: each person's streams carry that person's account alone.
func TestAChangeByOnePersonSendsNothingOnAnothersStream(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	a, b := e.person("Ann"), e.person("Bo")
	sa := openedStreams(e, a, e.gameEnv)[0]
	sb := openedStreams(e, b, e.gameEnv)[0]

	theme := settingCases()[1]
	a.mustSet(theme.a)
	acc := sa.nextAccount()
	requireSettings(t, "Ann's stream", acc.GetSettings(), settingsOf(theme.setA))

	// Bo changes next. The first account on Bo's stream is his own change, not
	// Ann's, which was made before it.
	pause := settingCases()[4]
	b.mustSet(pause.a)
	acc = sb.nextAccount()
	if acc.GetUser().GetId() != b.id {
		t.Errorf("Bo's stream sent the account of user %d", acc.GetUser().GetId())
	}
	requireSettings(t, "Bo's stream", acc.GetSettings(), settingsOf(pause.setA))

	// And Ann's next account holds hers alone.
	a.mustSet(pause.b)
	acc = sa.nextAccount()
	requireSettings(t, "Ann's stream after Bo's change", acc.GetSettings(), settingsOf(theme.setA, pause.setB))
}

// 25: the heartbeat's token still names the list alone.
func TestAChangeOfAccountLeavesTheListsTokenAlone(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	p := e.person("Pia")
	token := e.watchUser(p, "").requireList().GetToken()

	p.mustSet(settingCases()[1].a)
	if _, err := p.setName("Other Name"); err != nil {
		t.Fatal(err)
	}

	w := e.watchUserRaw(p.name, p.token, token)
	acc := w.next().GetAccount()
	if acc == nil || acc.GetUser().GetDisplayName() != "Other Name" {
		t.Fatalf("the first message is not the changed account: %v", acc)
	}
	if hb := w.next().GetHeartbeat(); hb == nil || hb.GetToken() != token {
		t.Errorf("after a change of account the token %q is not answered with a heartbeat of it", token)
	}
	if got := e.watchUser(p, "").requireList().GetToken(); got != token {
		t.Errorf("the list's token is %q after a change of account, was %q", got, token)
	}
}

// ---- the lobby ----

// 27
func TestAChangeOfDisplayNameRefreshesTheLobbyOfAnUnstartedGame(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host, guest := e.person("Hana"), e.person("Gus")
	id, _ := host.create("table")
	join(guest, id)
	before := guest.game(id).GetVersion()

	watcher := e.watchLobby(guest, "")
	watcher.requireLobby(games(id), nil, nil)

	if _, err := host.setName("Hanna"); err != nil {
		t.Fatal(err)
	}
	named := func(lists *nommiev1.LobbyLists) bool {
		for _, g := range lists.GetMyGames() {
			if g.GetGameId() != id {
				continue
			}
			for _, seat := range g.GetSeats() {
				if h := seat.GetHuman(); h.GetUserId() == host.id && h.GetDisplayName() == "Hanna" {
					return true
				}
			}
		}
		return false
	}
	for !named(watcher.nextLists()) {
	}
	if got := guest.game(id).GetVersion(); got != before {
		t.Errorf("the game's version moved from %d to %d", before, got)
	}
}
