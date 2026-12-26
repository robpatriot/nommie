//go:build integration

package api_test

import (
	mathrand "math/rand/v2"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// stuckPlayer stays in every choice until released, then makes the first move
// its view allows.
type stuckPlayer struct {
	entered chan struct{}
	release chan struct{}
}

func (p *stuckPlayer) wait() {
	select {
	case p.entered <- struct{}{}:
	case <-p.release:
	}
	<-p.release
}

func (p *stuckPlayer) Bid(v engine.BiddingView, _ *mathrand.Rand) int {
	p.wait()
	for _, o := range v.Options {
		if o.Reason == 0 {
			return o.Tricks
		}
	}
	return 0
}

func (p *stuckPlayer) ChooseTrump(v engine.TrumpSelectionView, _ *mathrand.Rand) engine.Trump {
	p.wait()
	return v.Choices[0]
}

func (p *stuckPlayer) PlayCard(v engine.PlayingView, _ *mathrand.Rand) engine.Card {
	p.wait()
	return v.Playable[0]
}

// While as many AI moves as the choosing limit are held in their choices, a
// call that reads a game and a call that makes a move succeed. The game
// service's pool has only as many connections as there are choices held, so a
// choice that kept one would leave none for the calls.
func TestCallsSucceedWhileTheChoosingLimitIsHeld(t *testing.T) {
	t.Parallel()
	const choosing = 2 // as the runner of runnerOver is limited
	e := newAIEnv(t, false)
	config := e.acc.pool.Config()
	config.MaxConns = choosing
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	player := &stuckPlayer{entered: make(chan struct{}), release: make(chan struct{})}
	e.svc = gameservice.New(pool, discard(), player)
	e.client, e.base = e.serve(noAITurns{})

	held := []*aiTable{e.pregameOfOne(false), e.pregameOfOne(false)}
	for _, a := range held {
		a.leaveAtAnAIsTurn()
	}
	people := e.startedTable("Ann", "Ben", "Cat", "Don")

	runner := e.newRunner()
	release := sync.OnceFunc(func() { close(player.release) })
	// Registered after the runner's stop, so run before it.
	t.Cleanup(release)
	before := e.rec.count()
	for _, a := range held {
		runner.Play(t.Context(), storage.GameID(a.id))
	}
	for i := range choosing {
		select {
		case <-player.entered:
		case <-t.Context().Done():
			t.Fatalf("only %d choices began", i)
		}
	}

	if n := pool.Stat().AcquiredConns(); n != 0 {
		t.Errorf("%d connections are held by %d choices, want none", n, choosing)
	}
	// Each call fails the test if it is refused or does not answer in time.
	for _, a := range held {
		a.human.game(a.id)
	}
	snap := people.seats[0].game(people.id)
	actor, theirs := people.toAct(snap)
	made := people.move(actor, theirs, 0)
	if made.version != snap.GetVersion()+1 {
		t.Errorf("the move gave version %d, want %d", made.version, snap.GetVersion()+1)
	}

	// The move by a person was announced once; then each held choice is
	// stored and announced.
	release()
	e.rec.waitFor(t, before+1+choosing)
	e.requireNoRunnerTrouble()
}
