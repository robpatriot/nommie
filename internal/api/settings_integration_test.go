//go:build integration

package api_test

import (
	"net/http"
	"testing"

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
