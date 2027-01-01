// Package gamestream follows one game for one person: it decides what a
// stream of the game sends and when. It knows nothing of the transport; the
// API gives it somewhere to send and turns what it sends into messages.
package gamestream

import (
	"context"
	"errors"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// Games reads games. The game service is one.
type Games interface {
	View(ctx context.Context, id storage.GameID, player engine.PlayerID) (gameservice.Viewed, error)
	Version(ctx context.Context, id storage.GameID) (int64, error)
}

// A Notifier wakes a stream when its game may have changed.
type Notifier interface {
	// WatchGame returns a channel that receives whenever the game may have
	// changed, and a function that ends the watch.
	WatchGame(id storage.GameID) (changed <-chan struct{}, stop func())
}

// AITurns has the moves of AI players made.
type AITurns interface {
	// Play has the AI moves due in the game made. It does not wait for them.
	Play(ctx context.Context, id storage.GameID)
}

// A Sink is where a stream sends. An error from it ends the stream.
type Sink interface {
	// Snapshot sends the whole game as it now stands.
	Snapshot(gameservice.Viewed) error
	// Heartbeat says the stream is alive and the game is still at version.
	Heartbeat(version int64) error
	// Deleted says the game is gone. Nothing is sent after it.
	Deleted() error
}

// Streams opens streams of games.
type Streams struct {
	games    Games
	notifier Notifier
	aiTurns  AITurns
	permits  *liveness.Permits
	stopping <-chan struct{}
}

// New returns what opens streams, whose reads take permits. Closing stopping ends every open stream,
// so that its page connects again at once; nil never does.
func New(games Games, notifier Notifier, aiTurns AITurns, permits *liveness.Permits, stopping <-chan struct{}) *Streams {
	return &Streams{games: games, notifier: notifier, aiTurns: aiTurns, permits: permits, stopping: stopping}
}

// A stream is one person following one game.
type stream struct {
	games    Games
	notifier Notifier
	aiTurns  AITurns
	permits  *liveness.Permits
	id       storage.GameID
	player   engine.PlayerID
	sink     Sink
	// held is the version the person holds: the one they said they had,
	// then the latest sent. Nothing older is ever sent.
	held int64
	// aiDue says whether an AI is to act in the game at version held. It
	// depends on the game's state alone, so it stands while the version
	// does.
	aiDue bool
	// handed is the version at which the stream last had the AI move made,
	// or 0 for never.
	handed int64
}

// Run sends the game to sink as player may see it, now and after every
// change, until ctx ends, the game is deleted, the server stops or something
// fails. lastVersion is the version the person already holds, or 0.
//
// It returns nil when the game was deleted, after saying so, and when the
// server stopped. It returns ctx's error when ctx ended.
func (s *Streams) Run(ctx context.Context, id storage.GameID, player engine.PlayerID, lastVersion int64, sink Sink) error {
	return liveness.Follow(ctx, s.stopping, &stream{
		games: s.games, notifier: s.notifier, aiTurns: s.aiTurns, permits: s.permits,
		id: id, player: player, sink: sink, held: lastVersion,
	})
}

func (st *stream) Watch() (<-chan struct{}, func(), error) {
	changed, stop := st.notifier.WatchGame(st.id)
	return changed, stop, nil
}

// Open sends the game or, to someone who holds it as it stands, a heartbeat.
func (st *stream) Open(ctx context.Context) (liveness.Outcome, error) {
	viewed, err := st.view(ctx)
	if err != nil {
		return liveness.Quiet, err
	}
	st.aiDue = viewed.AIDue
	if viewed.AIDue {
		// AI players move as soon as their turn comes, so one found waiting
		// was left behind: the hand-over after the change that left it to
		// act was lost. Opening the game sets it going again.
		st.aiTurns.Play(ctx, st.id)
		st.handed = viewed.Version
	}
	if st.held != 0 && st.held == viewed.Version {
		return st.heartbeat()
	}
	return st.snapshot(viewed)
}

// Changed sends the game if it has moved on from what the person holds. A
// game that is gone ends the stream, once the person has been told.
func (st *stream) Changed(ctx context.Context) (liveness.Outcome, error) {
	viewed, err := st.view(ctx)
	if errors.Is(err, storage.ErrNoGame) {
		return liveness.Ended, st.sink.Deleted()
	}
	if err != nil {
		return liveness.Quiet, err
	}
	if viewed.Version <= st.held {
		return liveness.Quiet, nil
	}
	return st.snapshot(viewed)
}

// Silent checks the game, and has the move of an AI player made if the
// silence shows that it was left behind.
func (st *stream) Silent(ctx context.Context) (liveness.Outcome, error) {
	outcome, err := st.check(ctx)
	if err != nil || outcome == liveness.Ended {
		return outcome, err
	}
	if st.aiDue && st.handed != st.held {
		// Ten seconds of silence at an AI's turn mean the hand-over after
		// the change was lost: the call's time ran out while its commit
		// landed, or its server ended first. Once for each version, so that
		// a move that keeps failing does not gain a task from every stream
		// at every silence.
		st.aiTurns.Play(ctx, st.id)
		st.handed = st.held
	}
	return outcome, nil
}

// check sends the game if a change went unannounced, and a heartbeat if
// there was none.
func (st *stream) check(ctx context.Context) (liveness.Outcome, error) {
	version, err := liveness.Read(ctx, st.permits, func(ctx context.Context) (int64, error) {
		return st.games.Version(ctx, st.id)
	})
	if err != nil && !errors.Is(err, storage.ErrNoGame) {
		return liveness.Quiet, err
	}
	if err != nil || version > st.held {
		outcome, err := st.Changed(ctx)
		if err != nil || outcome != liveness.Quiet {
			return outcome, err
		}
		// The game read whole is no newer than what the person holds, so
		// there is nothing to send but the sign of life that was due.
	}
	return st.heartbeat()
}

func (st *stream) view(ctx context.Context) (gameservice.Viewed, error) {
	return liveness.Read(ctx, st.permits, func(ctx context.Context) (gameservice.Viewed, error) {
		return st.games.View(ctx, st.id, st.player)
	})
}

func (st *stream) snapshot(viewed gameservice.Viewed) (liveness.Outcome, error) {
	if err := st.sink.Snapshot(viewed); err != nil {
		return liveness.Quiet, err
	}
	st.held = viewed.Version
	st.aiDue = viewed.AIDue
	return liveness.Sent, nil
}

func (st *stream) heartbeat() (liveness.Outcome, error) {
	if err := st.sink.Heartbeat(st.held); err != nil {
		return liveness.Quiet, err
	}
	return liveness.Sent, nil
}
