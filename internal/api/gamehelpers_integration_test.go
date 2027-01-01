//go:build integration

package api_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/ratelimit"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/trace"
)

// The labels and difficulties of AI players, as a request names them.
const (
	pReckoner = "reckoner"
	pRandom   = "random"
	dStrong   = nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG
	dMedium   = nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM
	dWeak     = nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK
)

// gameLimit is a limit on calls that no game test comes near: a whole game
// makes thousands of calls.
var gameLimit = ratelimit.Limit{Burst: 1 << 24, Every: time.Nanosecond}

// missingGameID is an id no game has: ids come from a sequence that does not
// reach it in a fresh database.
const missingGameID int64 = 1 << 50

// noAITurns leaves every AI player's move unmade, so that a test of
// something else finds its game where it left it.
type noAITurns struct{}

func (noAITurns) Play(context.Context, storage.GameID) {}

// gameEnv serves the whole API over real HTTP, on a database of the test's
// own, and calls it with the generated client.
type gameEnv struct {
	t   *testing.T
	acc *accounts
	// base is the address everything of the API is served under.
	base   string
	client nommiev1connect.GameServiceClient
	logs   *sink
	people int
}

func newGameEnv(t *testing.T) *gameEnv {
	t.Helper()
	return newGameEnvWith(t, func(*api.Config) {})
}

func newGameEnvLimited(t *testing.T, limits api.Limits) *gameEnv {
	t.Helper()
	return newGameEnvWith(t, func(cfg *api.Config) { cfg.Limits = limits })
}

// newGameEnvWith serves the API as newGameEnv does, from a config that change
// has altered.
func newGameEnvWith(t *testing.T, change func(*api.Config)) *gameEnv {
	t.Helper()
	a := newAccounts(t, nil)
	logs := &sink{}
	cfg := api.Config{
		Log:      slogTo(logs),
		Auth:     a.svc,
		Accounts: account.New(a.pool),
		Admin:    admin.New(a.pool),
		Games:    gameservice.New(a.pool, discard(), nil),
		// Nothing listens, so a stream finds a change only at its own checks.
		Notifier:    notify.New(a.pool, discard()),
		AITurns:     noAITurns{},
		Streams:     uncheckedStreams(),
		StreamReads: liveness.NewPermits(6),
		Limits:      api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	}
	change(&cfg)
	srv := start(t, api.NewHandler(cfg))
	base := srv.URL + api.Prefix
	return &gameEnv{
		t:      t,
		acc:    a,
		base:   base,
		client: nommiev1connect.NewGameServiceClient(srv.Client(), base, compatible()),
		logs:   logs,
	}
}

// gamer is a signed-in person.
type gamer struct {
	g     *gameEnv
	id    int64
	name  string
	token string
}

func (g *gameEnv) person(name string) *gamer {
	g.t.Helper()
	g.people++
	n := strconv.Itoa(g.people)
	token, user := g.acc.signIn("sub-"+n, "person"+n+"@example.test", name)
	return &gamer{g: g, id: int64(user.ID), name: name, token: token}
}

// unreachableDatabase is the URL of a database where nothing listens, so every
// connection is refused. The port of a listener that has closed is no such
// place: another test's server may be given it.
const unreachableDatabase = "postgres://nobody@127.0.0.1:1/nothing"

// makeAdmin makes the person an admin, as a grant would, but records
// nothing in the audit log.
func (p *gamer) makeAdmin() {
	p.g.t.Helper()
	p.g.acc.makeAdmin(engine.PlayerID(p.id))
}

// adminClient returns a client of the admin service, at the address the
// game client calls.
func (g *gameEnv) adminClient() nommiev1connect.AdminServiceClient {
	return nommiev1connect.NewAdminServiceClient(newHTTPClient(g.t), g.base, compatible())
}

// gcall makes one call as the person, with the generated client.
func gcall[Req, Res any](p *gamer, rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error), msg *Req) (*Res, error) {
	req := connect.NewRequest(msg)
	req.Header().Set("Cookie", sessionCookie+"="+p.token)
	ctx, cancel := context.WithTimeout(p.g.t.Context(), time.Minute)
	defer cancel()
	res, err := rpc(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// gok makes the call and fails the test if it failed.
func gok[Req, Res any](p *gamer, rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error), msg *Req) *Res {
	p.g.t.Helper()
	res, err := gcall(p, rpc, msg)
	if err != nil {
		p.g.t.Fatalf("%s: the call failed: %v", p.name, err)
	}
	return res
}

// gver makes a call whose answer is the game's version, and returns it.
func gver[Req, Res any, PR interface {
	*Res
	GetVersion() int64
}](p *gamer, rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error), msg *Req) (int64, error) {
	res, err := gcall(p, rpc, msg)
	if err != nil {
		return 0, err
	}
	return PR(res).GetVersion(), nil
}

func (p *gamer) get(id int64) (*nommiev1.GameSnapshot, error) {
	res, err := gcall(p, p.g.client.GetGame, &nommiev1.GetGameRequest{GameId: id})
	if err != nil {
		return nil, err
	}
	return res.GetGame(), nil
}

// game returns the game as the person sees it.
func (p *gamer) game(id int64) *nommiev1.GameSnapshot {
	p.g.t.Helper()
	snap, err := p.get(id)
	if err != nil {
		p.g.t.Fatalf("%s: GetGame(%d): %v", p.name, id, err)
	}
	return snap
}

func (p *gamer) create(name string) (id, version int64) {
	p.g.t.Helper()
	res := gok(p, p.g.client.CreateGame, &nommiev1.CreateGameRequest{Name: name})
	return res.GetGameId(), res.GetVersion()
}

// unchanged requires the game to look as it did.
func (p *gamer) unchanged(id int64, before *nommiev1.GameSnapshot) {
	p.g.t.Helper()
	if after := p.game(id); !proto.Equal(before, after) {
		p.g.t.Errorf("the game changed:\n%v\nwas\n%v", after, before)
	}
}

// current returns the game's version.
func (p *gamer) current(id int64) int64 { return p.game(id).GetVersion() }

// fullPregame creates an unstarted game for the first person and seats the
// others in it, in order. Nobody is ready.
func (g *gameEnv) fullPregame(names ...string) (int64, []*gamer) {
	g.t.Helper()
	people := make([]*gamer, len(names))
	for i, n := range names {
		people[i] = g.person(n)
	}
	id, _ := people[0].create("table")
	for _, p := range people[1:] {
		gok(p, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: p.current(id)})
	}
	return id, people
}

// gameTable is a started game of four people, seat i+1 being seats[i].
type gameTable struct {
	g     *gameEnv
	id    int64
	seats [4]*gamer
}

func (g *gameEnv) startedTable(names ...string) *gameTable {
	g.t.Helper()
	id, people := g.fullPregame(names...)
	for _, p := range people {
		gok(p, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: p.current(id), Ready: true})
	}
	host := people[0]
	gok(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	tb := &gameTable{g: g, id: id}
	copy(tb.seats[:], people)
	return tb
}

// chosen is a move made from what a snapshot offered.
type chosen struct {
	tricks  int32
	trump   nommiev1.Trump
	card    *nommiev1.Card
	version int64
}

// move makes a move for the person to act, taken only from what their own
// snapshot offers: an allowed bid, a trump or a playable card. n picks among
// them; a negative n picks the first bid, which is the lowest. It returns what
// was chosen and the version the game answered with.
func (tb *gameTable) move(actor *gamer, s *nommiev1.GameSnapshot, n int) chosen {
	tb.g.t.Helper()
	c := tb.g.client
	pick := func(length int) int {
		if n < 0 {
			return 0
		}
		return n % length
	}
	var out chosen
	var err error
	switch {
	case s.GetBidding() != nil:
		var allowed []int32
		for _, o := range s.GetBidding().GetOptions() {
			if o.GetRefused() == nommiev1.BidReason_BID_REASON_UNSPECIFIED {
				allowed = append(allowed, o.GetTricks())
			}
		}
		if len(allowed) == 0 {
			tb.g.t.Fatalf("the snapshot offers %s no bid", actor.name)
		}
		out.tricks = allowed[pick(len(allowed))]
		out.version, err = gver(actor, c.Bid, &nommiev1.BidRequest{GameId: tb.id, Version: s.GetVersion(), Tricks: proto.Int32(out.tricks)})
	case s.GetTrumpSelection() != nil:
		choices := s.GetTrumpSelection().GetChoices()
		if len(choices) == 0 {
			tb.g.t.Fatalf("the snapshot offers %s no trump", actor.name)
		}
		out.trump = choices[pick(len(choices))]
		out.version, err = gver(actor, c.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: tb.id, Version: s.GetVersion(), Trump: out.trump})
	case s.GetPlaying() != nil:
		playable := s.GetPlaying().GetPlayable()
		if len(playable) == 0 {
			tb.g.t.Fatalf("the snapshot offers %s no card", actor.name)
		}
		out.card = playable[pick(len(playable))]
		out.version, err = gver(actor, c.PlayCard, &nommiev1.PlayCardRequest{GameId: tb.id, Version: s.GetVersion(), Card: out.card})
	default:
		tb.g.t.Fatalf("no move is due in phase %v", phaseOf(s))
	}
	if err != nil {
		tb.g.t.Fatalf("%s: a move taken from the snapshot was refused: %v", actor.name, err)
	}
	return out
}

// toAct returns the person to act in the snapshot's round, and their own
// snapshot.
func (tb *gameTable) toAct(s *nommiev1.GameSnapshot) (*gamer, *nommiev1.GameSnapshot) {
	tb.g.t.Helper()
	seat := roundOf(s).GetToAct()
	if seat < nommiev1.Seat_SEAT_1 || seat > nommiev1.Seat_SEAT_4 {
		tb.g.t.Fatalf("to_act is %v", seat)
	}
	actor := tb.seats[seat-1]
	return actor, actor.game(tb.id)
}

// ---- reading a snapshot ----

func progressOf(s *nommiev1.GameSnapshot) *nommiev1.GameProgress {
	switch {
	case s.GetBidding() != nil:
		return s.GetBidding().GetGame()
	case s.GetTrumpSelection() != nil:
		return s.GetTrumpSelection().GetGame()
	case s.GetPlaying() != nil:
		return s.GetPlaying().GetGame()
	case s.GetFinished() != nil:
		return s.GetFinished().GetGame()
	}
	return nil
}

func roundOf(s *nommiev1.GameSnapshot) *nommiev1.RoundState {
	switch {
	case s.GetBidding() != nil:
		return s.GetBidding().GetRound()
	case s.GetTrumpSelection() != nil:
		return s.GetTrumpSelection().GetRound()
	case s.GetPlaying() != nil:
		return s.GetPlaying().GetRound()
	}
	return nil
}

// phaseOf names the phase a snapshot is in.
func phaseOf(s *nommiev1.GameSnapshot) nommiev1.Phase {
	switch {
	case s.GetPregame() != nil:
		return nommiev1.Phase_PHASE_PREGAME
	case s.GetBidding() != nil:
		return nommiev1.Phase_PHASE_BIDDING
	case s.GetTrumpSelection() != nil:
		return nommiev1.Phase_PHASE_TRUMP_SELECTION
	case s.GetPlaying() != nil:
		return nommiev1.Phase_PHASE_PLAYING
	case s.GetFinished() != nil:
		return nommiev1.Phase_PHASE_FINISHED
	}
	return nommiev1.Phase_PHASE_UNSPECIFIED
}

// occupants returns the four seats of a started game.
func occupants(s *nommiev1.GameSnapshot) []*nommiev1.Occupant {
	return progressOf(s).GetSeats()
}

// handOf returns the viewer's own cards.
func handOf(s *nommiev1.GameSnapshot) []*nommiev1.Card { return roundOf(s).GetHand() }

// offered returns how many choices the snapshot offers its viewer: bids,
// trumps or playable cards.
func offered(s *nommiev1.GameSnapshot) int {
	switch {
	case s.GetBidding() != nil:
		return len(s.GetBidding().GetOptions())
	case s.GetTrumpSelection() != nil:
		return len(s.GetTrumpSelection().GetChoices())
	case s.GetPlaying() != nil:
		return len(s.GetPlaying().GetPlayable())
	}
	return 0
}

// cardText is a card as an error parameter writes it: its rank letter then
// its suit letter.
func cardText(c *nommiev1.Card) string {
	return string("23456789TJQKA"[c.GetRank()-2]) + string("CDHS"[c.GetSuit()-1])
}

func cardSet(cards []*nommiev1.Card) map[string]bool {
	set := map[string]bool{}
	for _, c := range cards {
		set[cardText(c)] = true
	}
	return set
}

func seatNumber(s nommiev1.Seat) string { return strconv.Itoa(int(s)) }

// ---- the failures the tables of "Errors" give ----

func params(kv ...string) map[string]string {
	if len(kv) == 0 {
		return nil
	}
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func wantRule(code nommiev1.ErrorCode, kv ...string) failure {
	return failure{connect.CodeFailedPrecondition, code, params(kv...)}
}

func wantDenied(code nommiev1.ErrorCode, kv ...string) failure {
	return failure{connect.CodePermissionDenied, code, params(kv...)}
}

func wantInvalid(field string) failure {
	return failure{connect.CodeInvalidArgument, nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, params("field", field)}
}

func wantConflict(sent, current int64) failure {
	return failure{connect.CodeAborted, nommiev1.ErrorCode_ERROR_CODE_VERSION_CONFLICT,
		params("sent", strconv.FormatInt(sent, 10), "current", strconv.FormatInt(current, 10))}
}

var wantNotFound = failure{connect.CodeNotFound, nommiev1.ErrorCode_ERROR_CODE_GAME_NOT_FOUND, nil}

// refused requires the call to have failed as the failure says.
func refused(t testing.TB, err error, want failure) {
	t.Helper()
	if err == nil {
		t.Fatalf("the call succeeded, want %v", want.code)
	}
	requireFailure(t, err, metaOf(t, err), want)
}

// refusedWith requires the call to have failed with the connect code and the
// error code, whatever the parameters, and returns the parameters.
func refusedWith(t testing.TB, err error, wantConnect connect.Code, wantCode nommiev1.ErrorCode) map[string]string {
	t.Helper()
	if err == nil {
		t.Fatalf("the call succeeded, want %v", wantCode)
	}
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("not a connect error: %v", err)
	}
	if ce.Code() != wantConnect {
		t.Errorf("connect code = %v, want %v", ce.Code(), wantConnect)
	}
	details := ce.Details()
	if len(details) != 1 {
		t.Fatalf("%d details in %v, want one", len(details), err)
	}
	msg, verr := details[0].Value()
	if verr != nil {
		t.Fatal(verr)
	}
	detail, ok := msg.(*nommiev1.ErrorDetail)
	if !ok {
		t.Fatalf("the detail is a %T", msg)
	}
	if detail.GetCode() != wantCode {
		t.Fatalf("code = %v, want %v (params %v)", detail.GetCode(), wantCode, detail.GetParams())
	}
	return detail.GetParams()
}

// refusedAny requires the call to have been refused by the server's own code,
// with some code other than an internal fault. It returns that code.
func refusedAny(t testing.TB, err error) nommiev1.ErrorCode {
	t.Helper()
	if err == nil {
		t.Fatal("the call succeeded, want it refused")
	}
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("not a connect error: %v", err)
	}
	details := ce.Details()
	if len(details) != 1 {
		t.Fatalf("%d details in %v, want one", len(details), err)
	}
	msg, verr := details[0].Value()
	if verr != nil {
		t.Fatal(verr)
	}
	detail, ok := msg.(*nommiev1.ErrorDetail)
	if !ok {
		t.Fatalf("the detail is a %T", msg)
	}
	if code := detail.GetCode(); code == nommiev1.ErrorCode_ERROR_CODE_INTERNAL || code == nommiev1.ErrorCode_ERROR_CODE_UNSPECIFIED {
		t.Fatalf("refused as a fault: %v", detail)
	}
	if !trace.Valid(detail.GetTraceId()) {
		t.Errorf("trace id %q is not well-formed", detail.GetTraceId())
	}
	return detail.GetCode()
}

// ---- stored rows ----

// storedRows counts, for each table that holds rows of a game, the rows of
// that game. The tables are found in the database's catalogue, so a table
// added later is counted too.
func storedRows(t testing.TB, pool *pgxpool.Pool, id int64) map[string]int {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT table_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name = 'game_id'`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, name := range names {
		var n int
		q := "SELECT count(*) FROM " + pgx.Identifier{name}.Sanitize() + " WHERE game_id = $1"
		if err := pool.QueryRow(ctx, q, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		counts[name] = n
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM games WHERE id = $1", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	counts["games"] = n
	return counts
}

func countUsers(t testing.TB, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM users").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
