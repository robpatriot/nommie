//go:build staging && release

package stagingcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/robpatriot/nommie/internal/api"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
)

// The figures of the play during a deploy, in one place.
const (
	// playPace is how long after a person's turn arrives they move.
	playPace = 100 * time.Millisecond
	// maxStreamGap bounds the time from a stream's clean end to the first
	// message of the stream that replaces it.
	maxStreamGap = 2 * time.Second
	// maxStall bounds the time between one new snapshot and the next.
	maxStall = 2 * time.Second
	// restLimit bounds the wait for the game to come to rest after the deploy.
	restLimit = 10 * time.Second

	// logLead is how long before the deploy's start the logs are read from.
	logLead = 5 * time.Second
	// callLimit bounds every unary call.
	callLimit = 30 * time.Second
	// readyLimit bounds the wait, before the deploy, for the streams to be
	// open and each person to have moved.
	readyLimit = 30 * time.Second
	// endLimit bounds the wait for the goroutines to end.
	endLimit = 15 * time.Second
	// errorPause is the pause before a stream that ended with an error is
	// opened again, so that a fault does not become a flood of calls.
	errorPause = 200 * time.Millisecond

	errorDetailType = "nommie.v1.ErrorDetail"
)

// answered reports whether a backend answered the call: it succeeded, or
// failed with the API's own error detail. Anything else, such as a status
// Caddy wrote or a broken connection, carries no such detail.
func answered(err error) bool {
	if err == nil {
		return true
	}
	var ce *connect.Error
	if !errors.As(err, &ce) {
		return false
	}
	for _, d := range ce.Details() {
		if d.Type() == errorDetailType {
			return true
		}
	}
	return false
}

// describe names an error by its transport code and, when a backend sent
// one, its API code.
func describe(err error) string {
	if err == nil {
		return "no error"
	}
	var ce *connect.Error
	if !errors.As(err, &ce) {
		return err.Error()
	}
	text := ce.Code().String()
	for _, d := range ce.Details() {
		if msg, verr := d.Value(); verr == nil {
			if detail, ok := msg.(*nommiev1.ErrorDetail); ok {
				text += " " + detail.GetCode().String()
			}
		}
	}
	if !answered(err) {
		text += " (not from a backend)"
	}
	return text + ": " + err.Error()
}

type snapRec struct {
	person  int
	at      time.Time
	game    int64
	version int64
}

type moveRec struct {
	person    int
	procedure string
	game      int64
	sent      int64
	answered  int64
	err       error
}

type callRec struct {
	at   time.Time
	name string
	err  error
}

// streamRun is one opening of a stream, from the attempt to its end.
type streamRun struct {
	person  int
	kind    string
	game    int64
	opened  time.Time
	first   time.Time
	ended   time.Time
	err     error
	deleted bool
	// ours marks an end the test caused: it stopped, or the game finished.
	ours bool
}

func (r *streamRun) cleanEnd() bool {
	return r.err == nil && !r.deleted && !r.ours && !r.ended.IsZero()
}

type gameRec struct {
	id      int64
	started int64
	final   *nommiev1.GameSnapshot
}

type arrival struct {
	snap *nommiev1.GameSnapshot
	at   time.Time
}

type person struct {
	name   string
	games  nommiev1connect.GameServiceClient
	users  nommiev1connect.UserServiceClient
	moveCh chan arrival
	// Guarded by play.mu.
	lastSnap map[int64]*nommiev1.GameSnapshot
	token    string
}

// play is two people playing a game with two AI players through the site.
// Goroutines record what they see under mu and never call the test; finish
// judges it all once they have ended.
type play struct {
	people      [2]*person
	deployStart time.Time

	cancelRun, cancelMoves context.CancelFunc
	streams, movers        sync.WaitGroup
	setups                 sync.WaitGroup
	stopOnce               sync.Once

	// setupMu guards stopping and settingUp. A set-up is added to setups
	// only while not stopping, so waiting for setups after stopping is set
	// never races an Add.
	setupMu   sync.Mutex
	stopping  bool
	settingUp bool

	mu       sync.Mutex
	cur      int64
	curCh    chan struct{}
	snaps    []snapRec
	moves    []moveRec
	calls    []callRec
	runs     []*streamRun
	games    []*gameRec
	problems []string
}

func (p *play) problem(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.problems = append(p.problems, fmt.Sprintf(format, args...))
}

// call makes one unary call as a person and records it.
func call[Req, Res any](ctx context.Context, p *play, i int, name string,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error), msg *Req,
) (*Res, error) {
	cctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	at := time.Now()
	res, err := rpc(cctx, connect.NewRequest(msg))
	p.mu.Lock()
	p.calls = append(p.calls, callRec{at: at, name: name, err: err})
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// waitGroup waits for the group for at most the limit.
func waitGroup(wg *sync.WaitGroup, limit time.Duration) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

// pause waits for the duration or the context.
func pause(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// actsNow reports whether the snapshot shows its viewer to act: the options,
// choices or playable cards are set only then.
func actsNow(s *nommiev1.GameSnapshot) bool {
	switch {
	case s.GetBidding() != nil:
		return len(s.GetBidding().GetOptions()) > 0
	case s.GetTrumpSelection() != nil:
		return len(s.GetTrumpSelection().GetChoices()) > 0
	case s.GetPlaying() != nil:
		return len(s.GetPlaying().GetPlayable()) > 0
	}
	return false
}

// movesIn counts the moves a snapshot shows were made in its game.
func movesIn(s *nommiev1.GameSnapshot) int {
	var progress *nommiev1.GameProgress
	n := 0
	switch {
	case s.GetBidding() != nil:
		progress = s.GetBidding().GetGame()
		n = len(s.GetBidding().GetBids())
	case s.GetTrumpSelection() != nil:
		progress = s.GetTrumpSelection().GetGame()
		n = 4
	case s.GetPlaying() != nil:
		progress = s.GetPlaying().GetGame()
		n = 4 + 1 + 4*len(s.GetPlaying().GetTricks()) + len(s.GetPlaying().GetPlays())
	case s.GetFinished() != nil:
		progress = s.GetFinished().GetGame()
	default:
		return 0
	}
	for _, r := range progress.GetCompleted() {
		n += 4 + 1 + 4*int(r.GetHandSize())
	}
	return n
}

func (p *play) currentGame() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cur
}

func (p *play) heldVersion(i int, game int64) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.people[i].lastSnap[game].GetVersion()
}

// publish makes the game the current one, and wakes whoever waits for it.
func (p *play) publish(game int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cur = game
	p.games = append(p.games, &gameRec{id: game})
	close(p.curCh)
	p.curCh = make(chan struct{})
}

// waitNext waits for a game other than the given one to become current.
func (p *play) waitNext(ctx context.Context, game int64) (int64, bool) {
	for {
		p.mu.Lock()
		id, ch := p.cur, p.curCh
		p.mu.Unlock()
		if id != game {
			return id, true
		}
		select {
		case <-ctx.Done():
			return 0, false
		case <-ch:
		}
	}
}

// newGame makes and starts a game of the two people and two default AI
// players, each call carrying the version the one before answered.
func (p *play) newGame(ctx context.Context) error {
	host, guest := p.people[0], p.people[1]
	created, err := call(ctx, p, 0, "CreateGame", host.games.CreateGame, &nommiev1.CreateGameRequest{})
	if err != nil {
		return fmt.Errorf("creating the game: %w", err)
	}
	id, version := created.GetGameId(), created.GetVersion()
	p.publish(id)

	joined, err := call(ctx, p, 1, "JoinGame", guest.games.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: version})
	if err != nil {
		return fmt.Errorf("joining game %d: %w", id, err)
	}
	version = joined.GetVersion()
	// The page's Add button seats the first player offered, at its first
	// difficulty.
	offers, err := call(ctx, p, 0, "ListAIPlayers", host.games.ListAIPlayers, &nommiev1.ListAIPlayersRequest{})
	if err != nil {
		return fmt.Errorf("listing the AI players: %w", err)
	}
	if len(offers.GetOfferedAi()) == 0 {
		return errors.New("no AI player is offered")
	}
	offer := offers.GetOfferedAi()[0]
	difficulty := nommiev1.AiDifficulty_AI_DIFFICULTY_UNSPECIFIED
	if len(offer.GetDifficulties()) > 0 {
		difficulty = offer.GetDifficulties()[0]
	}
	for range 2 {
		added, err := call(ctx, p, 0, "AddAI", host.games.AddAI, &nommiev1.AddAIRequest{
			GameId: id, Version: version, Personality: offer.GetPersonality(), Difficulty: difficulty,
		})
		if err != nil {
			return fmt.Errorf("adding an AI player to game %d: %w", id, err)
		}
		version = added.GetVersion()
	}
	ready, err := call(ctx, p, 0, "SetReady", host.games.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: version, Ready: true})
	if err != nil {
		return fmt.Errorf("host ready in game %d: %w", id, err)
	}
	ready, err = call(ctx, p, 1, "SetReady", guest.games.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: ready.GetVersion(), Ready: true})
	if err != nil {
		return fmt.Errorf("guest ready in game %d: %w", id, err)
	}
	started, err := call(ctx, p, 0, "StartGame", host.games.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: ready.GetVersion()})
	if err != nil {
		return fmt.Errorf("starting game %d: %w", id, err)
	}
	p.mu.Lock()
	p.games[len(p.games)-1].started = started.GetVersion()
	p.mu.Unlock()
	return nil
}

// advance starts the game that follows a finished one, unless play is
// stopping or the next game is already being set up. The set-up runs in a
// goroutine of its own, so that neither person's stream is held up: both
// move to the new game as soon as CreateGame publishes it.
func (p *play) advance(ctx context.Context, finished int64) {
	p.setupMu.Lock()
	defer p.setupMu.Unlock()
	if p.stopping || p.settingUp || p.currentGame() != finished {
		return
	}
	p.settingUp = true
	p.setups.Add(1)
	go func() {
		defer p.setups.Done()
		err := p.newGame(ctx)
		p.setupMu.Lock()
		p.settingUp = false
		p.setupMu.Unlock()
		if err != nil {
			p.problem("starting the game that follows game %d: %v", finished, err)
		}
	}()
}

func (p *play) newRun(i int, kind string, game int64) *streamRun {
	r := &streamRun{person: i, kind: kind, game: game, opened: time.Now()}
	p.mu.Lock()
	p.runs = append(p.runs, r)
	p.mu.Unlock()
	return r
}

func (p *play) gotMessage(r *streamRun, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.first.IsZero() {
		r.first = at
	}
}

func (p *play) endRun(r *streamRun, ended time.Time, err error, ours, deleted bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r.ended, r.err, r.ours, r.deleted = ended, err, ours, deleted
	if ours {
		r.err = nil
	}
}

func (p *play) recordSnapshot(i int, at time.Time, s *nommiev1.GameSnapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.snaps = append(p.snaps, snapRec{person: i, at: at, game: s.GetGameId(), version: s.GetVersion()})
	p.people[i].lastSnap[s.GetGameId()] = s
	for _, g := range p.games {
		if g.id == s.GetGameId() && (g.final == nil || s.GetVersion() > g.final.GetVersion()) {
			g.final = s
		}
	}
}

// watchGame holds one stream on the game until it ends. It reports whether
// the game finished, and whether the stream ended with an error.
func (p *play) watchGame(ctx context.Context, i int, game int64) (finished, failed bool) {
	pe := p.people[i]
	run := p.newRun(i, "game", game)
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req := connect.NewRequest(&nommiev1.WatchGameRequest{GameId: game, LastVersion: p.heldVersion(i, game)})
	stream, err := pe.games.WatchGame(sctx, req)
	if err != nil {
		p.endRun(run, time.Now(), err, ctx.Err() != nil, false)
		return false, ctx.Err() == nil
	}
	defer func() { _ = stream.Close() }()
	deleted := false
receiving:
	for stream.Receive() {
		now := time.Now()
		p.gotMessage(run, now)
		msg := stream.Msg()
		switch {
		case msg.GetSnapshot() != nil:
			s := msg.GetSnapshot()
			p.recordSnapshot(i, now, s)
			if s.GetFinished() != nil {
				finished = true
				break receiving
			}
			if actsNow(s) {
				select {
				case pe.moveCh <- arrival{snap: s, at: now}:
				default:
					p.problem("person %d: a turn arrived while %d others waited", i+1, cap(pe.moveCh))
				}
			}
		case msg.GetDeleted() != nil:
			deleted = true
			break receiving
		}
	}
	ended := time.Now()
	streamErr := stream.Err()
	if finished || deleted {
		streamErr = nil
	}
	ours := ctx.Err() != nil || finished
	p.endRun(run, ended, streamErr, ours, deleted)
	return finished, streamErr != nil && !ours
}

// gameStream keeps one game stream open for a person, opening it again at
// once when a server ends it and on the next game when one finishes.
func (p *play) gameStream(ctx context.Context, i int) {
	defer p.streams.Done()
	game := p.currentGame()
	for ctx.Err() == nil {
		finished, failed := p.watchGame(ctx, i, game)
		switch {
		case finished:
			p.advance(ctx, game)
			next, ok := p.waitNext(ctx, game)
			if !ok {
				return
			}
			game = next
		case failed:
			pause(ctx, errorPause)
		}
	}
}

// watchUser holds one user stream until it ends and reports whether it ended
// with an error.
func (p *play) watchUser(ctx context.Context, i int) (failed bool) {
	pe := p.people[i]
	run := p.newRun(i, "user", 0)
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p.mu.Lock()
	token := pe.token
	p.mu.Unlock()
	stream, err := pe.users.WatchUser(sctx, connect.NewRequest(&nommiev1.WatchUserRequest{LastToken: token}))
	if err != nil {
		p.endRun(run, time.Now(), err, ctx.Err() != nil, false)
		return ctx.Err() == nil
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
		now := time.Now()
		p.gotMessage(run, now)
		msg := stream.Msg()
		p.mu.Lock()
		switch {
		case msg.GetWaitingGames() != nil:
			pe.token = msg.GetWaitingGames().GetToken()
		case msg.GetHeartbeat() != nil:
			pe.token = msg.GetHeartbeat().GetToken()
		}
		p.mu.Unlock()
	}
	ended := time.Now()
	streamErr := stream.Err()
	ours := ctx.Err() != nil
	p.endRun(run, ended, streamErr, ours, false)
	return streamErr != nil && !ours
}

func (p *play) userStream(ctx context.Context, i int) {
	defer p.streams.Done()
	for ctx.Err() == nil {
		if p.watchUser(ctx, i) {
			pause(ctx, errorPause)
		}
	}
}

// move makes the first allowed move the snapshot offers.
func (p *play) move(ctx context.Context, i int, s *nommiev1.GameSnapshot) {
	pe := p.people[i]
	rec := moveRec{person: i, game: s.GetGameId(), sent: s.GetVersion()}
	switch {
	case s.GetBidding() != nil:
		rec.procedure = "Bid"
		var tricks *int32
		for _, o := range s.GetBidding().GetOptions() {
			if o.GetRefused() == nommiev1.BidReason_BID_REASON_UNSPECIFIED {
				tricks = proto.Int32(o.GetTricks())
				break
			}
		}
		if tricks == nil {
			p.problem("person %d: the snapshot of game %d at version %d offers no bid", i+1, rec.game, rec.sent)
			return
		}
		res, err := call(ctx, p, i, "Bid", pe.games.Bid, &nommiev1.BidRequest{GameId: rec.game, Version: rec.sent, Tricks: tricks})
		rec.answered, rec.err = res.GetVersion(), err
	case s.GetTrumpSelection() != nil:
		rec.procedure = "ChooseTrump"
		choices := s.GetTrumpSelection().GetChoices()
		if len(choices) == 0 {
			return
		}
		res, err := call(ctx, p, i, "ChooseTrump", pe.games.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: rec.game, Version: rec.sent, Trump: choices[0]})
		rec.answered, rec.err = res.GetVersion(), err
	case s.GetPlaying() != nil:
		rec.procedure = "PlayCard"
		playable := s.GetPlaying().GetPlayable()
		if len(playable) == 0 {
			return
		}
		res, err := call(ctx, p, i, "PlayCard", pe.games.PlayCard, &nommiev1.PlayCardRequest{GameId: rec.game, Version: rec.sent, Card: playable[0]})
		rec.answered, rec.err = res.GetVersion(), err
	default:
		return
	}
	p.mu.Lock()
	p.moves = append(p.moves, rec)
	p.mu.Unlock()
}

// mover makes a person's moves, each one playPace after the snapshot that
// showed them to act arrived and never twice from one snapshot. moveCtx stops
// the waiting; a call already begun runs to its end on callCtx.
func (p *play) mover(moveCtx, callCtx context.Context, i int) {
	defer p.movers.Done()
	acted := map[int64]int64{}
	for {
		select {
		case <-moveCtx.Done():
			return
		case a := <-p.people[i].moveCh:
			game, version := a.snap.GetGameId(), a.snap.GetVersion()
			if v, ok := acted[game]; ok && version <= v {
				continue
			}
			timer := time.NewTimer(time.Until(a.at.Add(playPace)))
			select {
			case <-moveCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			acted[game] = version
			p.move(callCtx, i, a.snap)
		}
	}
}

// stop ends every goroutine, and waits for them.
func (p *play) stop(t *testing.T) {
	t.Helper()
	p.stopOnce.Do(func() {
		p.setupMu.Lock()
		p.stopping = true
		p.setupMu.Unlock()
		p.cancelRun()
		done := make(chan struct{})
		go func() {
			p.movers.Wait()
			p.setups.Wait()
			p.streams.Wait()
			close(done)
		}()
		timer := time.NewTimer(endLimit)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			t.Errorf("the players' goroutines had not ended %s after they were stopped", endLimit)
		}
	})
}

// startPlay signs in two people, starts a game of them and two AI players,
// opens their streams and returns once each person has moved, so that the
// game is in play when the deploy begins. The players are stopped when the test ends, however it ends.
func startPlay(t *testing.T) *play {
	t.Helper()
	runCtx, cancelRun := context.WithCancel(t.Context())
	moveCtx, cancelMoves := context.WithCancel(runCtx)
	p := &play{cancelRun: cancelRun, cancelMoves: cancelMoves, curCh: make(chan struct{})}
	t.Cleanup(func() {
		cancelMoves()
		p.stop(t)
	})

	setup, cancelSetup := context.WithTimeout(runCtx, readyLimit)
	defer cancelSetup()
	for i := range p.people {
		sess, err := signIn(setup)
		if err != nil {
			t.Fatalf("signing in person %d: %v", i+1, err)
		}
		client := &http.Client{Transport: compatibleTransport{next: newTransport()}, Jar: sess.jar}
		base := siteURL + api.Prefix
		p.people[i] = &person{
			name:     sess.name,
			games:    nommiev1connect.NewGameServiceClient(client, base),
			users:    nommiev1connect.NewUserServiceClient(client, base),
			moveCh:   make(chan arrival, 16),
			lastSnap: map[int64]*nommiev1.GameSnapshot{},
		}
	}
	if err := p.newGame(setup); err != nil {
		t.Fatalf("starting the game: %v", err)
	}

	for i := range p.people {
		p.streams.Add(2)
		go p.gameStream(runCtx, i)
		go p.userStream(runCtx, i)
		p.movers.Add(1)
		go p.mover(moveCtx, runCtx, i)
	}

	deadline := time.Now().Add(readyLimit)
	for !p.ready() {
		if time.Now().After(deadline) {
			t.Fatalf("within %s the four streams were not all open and both people had not moved", readyLimit)
		}
		pause(runCtx, 50*time.Millisecond)
	}

	p.deployStart = time.Now()
	return p
}

// ready reports whether every stream has had a message and each person has
// had a move answered.
func (p *play) ready() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	got := map[string]bool{}
	for _, r := range p.runs {
		if !r.first.IsZero() {
			got[fmt.Sprint(r.person, r.kind)] = true
		}
	}
	moved := map[int]bool{}
	for _, m := range p.moves {
		if m.err == nil {
			moved[m.person] = true
		}
	}
	return len(got) == 4 && len(moved) == 2
}

// atRest reports whether a game, as one person sees it, waits for a person
// or is finished.
func atRest(s *nommiev1.GameSnapshot) bool {
	return s.GetFinished() != nil || actsNow(s)
}

// awaitRest waits, within restLimit, until the game rests and each person's
// game stream holds the version GetGame answers. It returns what the last
// look found, and the first person's GetGame snapshot.
func (p *play) awaitRest(ctx context.Context) (resting, matching bool, final *nommiev1.GameSnapshot, detail string) {
	deadline := time.Now().Add(restLimit)
	for {
		game := p.currentGame()
		var snaps [2]*nommiev1.GameSnapshot
		var errs [2]error
		for i := range snaps {
			res, err := call(ctx, p, i, "GetGame", p.people[i].games.GetGame, &nommiev1.GetGameRequest{GameId: game})
			snaps[i], errs[i] = res.GetGame(), err
		}
		resting = errs[0] == nil && errs[1] == nil && (atRest(snaps[0]) || atRest(snaps[1]))
		matching = true
		detail = ""
		for i := range snaps {
			held := p.heldVersion(i, game)
			if errs[i] != nil || snaps[i].GetVersion() != held {
				matching = false
				detail += fmt.Sprintf("person %d: GetGame answers version %d (error %v), the stream holds %d; ", i+1, snaps[i].GetVersion(), errs[i], held)
			}
		}
		final = snaps[0]
		if (resting && matching) || time.Now().After(deadline) {
			return resting, matching, final, detail
		}
		pause(ctx, 100*time.Millisecond)
	}
}

type verdict struct{ fails []string }

func (v *verdict) failf(format string, args ...any) {
	v.fails = append(v.fails, fmt.Sprintf(format, args...))
}

func inSpan(at, from, to time.Time) bool { return !at.Before(from) && !at.After(to) }

// logFaults are the lines of a backend's log that record a server's error: at
// level ERROR, or a request answered with a status of 500 or more. A line that
// is not a JSON record is passed over.
func logFaults(log taskLog) []string {
	var faults []string
	for line := range strings.Lines(log.text) {
		var rec struct {
			Level  string `json:"level"`
			Status int    `json:"status"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil && (rec.Level == "ERROR" || rec.Status >= 500) {
			faults = append(faults, strings.TrimSpace(line))
		}
	}
	return faults
}

// figures are what the test reports on every run.
type figures struct {
	maxGap, maxStall time.Duration
	games            int
}

// checkStreams checks that every stream was cut by the deploy, ended cleanly
// and was soon replaced.
func (p *play) checkStreams(v *verdict, f *figures, start, end time.Time) {
	for i := range p.people {
		for _, kind := range []string{"game", "user"} {
			var runs []*streamRun
			for _, r := range p.runs {
				if r.person == i && r.kind == kind {
					runs = append(runs, r)
				}
			}
			cut := 0
			for k, r := range runs {
				if r.deleted && inSpan(r.ended, start, end) {
					v.failf("person %d's %s stream received a deleted message", i+1, kind)
				}
				if r.err != nil && inSpan(r.ended, start, end) {
					v.failf("person %d's %s stream opened at %s ended with an error: %s",
						i+1, kind, r.opened.Format("15:04:05.000"), describe(r.err))
				}
				if !r.cleanEnd() || !inSpan(r.ended, start, end) {
					continue
				}
				cut++
				if k+1 >= len(runs) {
					v.failf("person %d's %s stream ended cleanly at %s and was not opened again",
						i+1, kind, r.ended.Format("15:04:05.000"))
					continue
				}
				next := runs[k+1]
				if next.first.IsZero() {
					v.failf("the %s stream of person %d opened at %s after a clean end sent no message",
						kind, i+1, next.opened.Format("15:04:05.000"))
					continue
				}
				gap := next.first.Sub(r.ended)
				f.maxGap = max(f.maxGap, gap)
				if gap >= maxStreamGap {
					v.failf("person %d's %s stream was without a message for %s after it ended cleanly (limit %s)",
						i+1, kind, gap, maxStreamGap)
				}
			}
			if cut == 0 {
				v.failf("person %d's %s stream did not end cleanly during the deploy", i+1, kind)
			}
		}
	}
}

// checkGame checks that the game never stalled, that every move was taken
// once and none was lost, that no stream went back to an older version, and
// that a backend answered every call.
func (p *play) checkGame(v *verdict, f *figures, start, end time.Time, final *nommiev1.GameSnapshot) {
	first := map[[2]int64]time.Time{}
	for _, s := range p.snaps {
		k := [2]int64{s.game, s.version}
		if at, ok := first[k]; !ok || s.at.Before(at) {
			first[k] = s.at
		}
	}
	var times []time.Time
	for _, at := range first {
		if inSpan(at, start, end) {
			times = append(times, at)
		}
	}
	slices.SortFunc(times, func(a, b time.Time) int { return a.Compare(b) })
	// The deploy's start and its return are edges of the series, so a game
	// that freezes and stays frozen until the return fails too.
	times = append(append([]time.Time{start}, times...), end)
	for k := 1; k < len(times); k++ {
		gap := times[k].Sub(times[k-1])
		if gap > f.maxStall {
			f.maxStall = gap
		}
		if gap >= maxStall {
			v.failf("no new snapshot between %s and %s (%s, limit %s)",
				times[k-1].Format("15:04:05.000"), times[k].Format("15:04:05.000"), gap, maxStall)
		}
	}

	for _, m := range p.moves {
		switch {
		case m.err != nil:
			v.failf("person %d's %s from version %d of game %d was not answered with success: %s",
				m.person+1, m.procedure, m.sent, m.game, describe(m.err))
		case m.answered != m.sent+1:
			v.failf("person %d's %s from version %d of game %d was answered with version %d",
				m.person+1, m.procedure, m.sent, m.game, m.answered)
		}
	}

	last := map[[2]int64]int64{}
	for _, s := range p.snaps {
		k := [2]int64{int64(s.person), s.game}
		if prev, ok := last[k]; ok && s.version < prev {
			v.failf("person %d's stream sent version %d of game %d after version %d", s.person+1, s.version, s.game, prev)
		}
		last[k] = s.version
	}

	f.games = len(p.games)
	for k, g := range p.games {
		snap := g.final
		if k == len(p.games)-1 && final != nil && final.GetGameId() == g.id {
			snap = final
		}
		switch {
		case g.started == 0:
			v.failf("StartGame of game %d was never answered", g.id)
		case snap == nil:
			v.failf("no snapshot of game %d at its end", g.id)
		default:
			if got, want := snap.GetVersion()-g.started, int64(movesIn(snap)); got != want {
				v.failf("game %d went from version %d to %d, %d, but its final snapshot shows %d moves",
					g.id, g.started, snap.GetVersion(), got, want)
			}
		}
	}

	for _, c := range p.calls {
		if inSpan(c.at, start, end) && !answered(c.err) {
			v.failf("%s at %s was not answered by a backend: %s", c.name, c.at.Format("15:04:05.000"), describe(c.err))
		}
	}
	for _, r := range p.runs {
		if r.err != nil && !answered(r.err) && inSpan(r.ended, start, end) {
			v.failf("a %s stream of person %d was not answered by a backend: %s", r.kind, r.person+1, describe(r.err))
		}
	}
}

// finish stops the people moving, waits for the game to rest, reads the logs
// and judges the whole play. Every check is made and every
// failure reported.
func (p *play) finish(t *testing.T, c1, c2 string) {
	t.Helper()
	returned := time.Now()
	v := &verdict{}

	p.setupMu.Lock()
	p.stopping = true
	p.setupMu.Unlock()
	p.cancelMoves()
	if !waitGroup(&p.movers, endLimit) {
		v.failf("the movers had not ended %s after they were stopped", endLimit)
	}
	// A set-up begun before stopping runs to its end, so that the game is
	// whole when it is judged.
	if !waitGroup(&p.setups, endLimit) {
		v.failf("a game's set-up had not ended %s after play stopped", endLimit)
	}

	ctx, cancel := context.WithTimeout(t.Context(), restLimit+2*callLimit)
	defer cancel()
	resting, matching, final, detail := p.awaitRest(ctx)
	if !resting {
		v.failf("the game had not come to rest on a person's turn or finished within %s", restLimit)
	} else if !matching {
		v.failf("%s", detail)
	}
	p.stop(t)

	// Each backend of the two versions, whose log is whole once an old one has
	// exited. Swarm may have removed the container of one.
	unread := map[string]bool{}
	for deadline := time.Now().Add(endLimit); ; pause(ctx, 200*time.Millisecond) {
		exiting := false
		for _, b := range relTasks(t, backendService) {
			image := b.Spec.ContainerSpec.Image
			old := strings.Contains(image, c1)
			if old || strings.Contains(image, c2) {
				unread[b.ID] = true
				exiting = exiting || old && b.Status.State == "running"
			}
		}
		if !exiting {
			break
		}
		if time.Now().After(deadline) {
			v.failf("an old backend still ran %s after the game came to rest", endLimit)
			break
		}
	}
	since := p.deployStart.Add(-logLead).UTC().Format(time.RFC3339Nano)
	logs, err := taskLogs(serviceLabel, backendService, "--since", since)
	if err != nil {
		v.failf("the backends' logs were not read completely: %v", err)
	}
	for _, l := range logs {
		delete(unread, l.task)
		for _, line := range logFaults(l) {
			v.failf("backend %s logged a server's error: %s", l.task, line)
		}
	}
	for task := range unread {
		v.failf("backend %s has no container to read the log of", task)
	}

	p.mu.Lock()
	var f figures
	for _, pr := range p.problems {
		v.failf("%s", pr)
	}
	p.checkStreams(v, &f, p.deployStart, returned)
	p.checkGame(v, &f, p.deployStart, returned, final)
	p.mu.Unlock()

	t.Logf("deploy play: longest stream gap %s, longest stall %s; games played %d", f.maxGap, f.maxStall, f.games)
	for _, fail := range v.fails {
		t.Error(fail)
	}
}
