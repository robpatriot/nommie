// Package gamestream follows one game for one person: it decides what a
// stream of the game sends and when. It knows nothing of the transport; the
// API gives it somewhere to send and turns what it sends into messages.
package gamestream

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

const (
	// heartbeatInterval is how long a stream stays silent. It bounds two
	// things: how long a page shows a game whose change was never announced
	// to this server, and, a few times over, how long a page takes to notice
	// a connection that died without a word.
	heartbeatInterval = 10 * time.Second

	// readTimeout is how long one read of the database may take: what a
	// unary call has. A stream has no limit of its own, so without this a
	// database that stopped answering would hold the stream, and a
	// connection, for good.
	readTimeout = 3 * time.Second
)

// ErrStopping is returned for a stream opened once the server has begun to
// stop.
var ErrStopping = errors.New("the server is stopping")

// ErrReadTimeout is returned when a read of the database ran out of its
// time.
var ErrReadTimeout = errors.New("reading the game took too long")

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
	stopping <-chan struct{}
}

// New returns what opens streams. Closing stopping ends every open stream,
// so that its page connects again at once; nil never does.
func New(games Games, notifier Notifier, aiTurns AITurns, stopping <-chan struct{}) *Streams {
	return &Streams{games: games, notifier: notifier, aiTurns: aiTurns, stopping: stopping}
}

// A stream is one person following one game.
type stream struct {
	games  Games
	id     storage.GameID
	player engine.PlayerID
	sink   Sink
	// held is the version the person holds: the one they said they had,
	// then the latest sent. Nothing older is ever sent.
	held int64
	// sent counts the messages sent.
	sent int
}

// Run sends the game to sink as player may see it, now and after every
// change, until ctx ends, the game is deleted, the server stops or something
// fails. lastVersion is the version the person already holds, or 0.
//
// It returns nil when the game was deleted, after saying so, and when the
// server stopped. It returns ctx's error when ctx ended.
func (s *Streams) Run(ctx context.Context, id storage.GameID, player engine.PlayerID, lastVersion int64, sink Sink) error {
	select {
	case <-s.stopping:
		// Ending this stream cleanly would have the page open another at
		// once, on a server that is leaving.
		return ErrStopping
	default:
	}

	// Watch before reading, so that a change that commits between the two
	// still wakes the stream.
	changed, stop := s.notifier.WatchGame(id)
	defer stop()

	st := &stream{games: s.games, id: id, player: player, sink: sink}
	viewed, err := st.view(ctx)
	if err != nil {
		return err
	}
	if viewed.AIDue {
		// AI players move as soon as their turn comes, so one found waiting
		// was left behind: the server that should have moved it stopped
		// first. Opening the game is what sets it going again.
		s.aiTurns.Play(ctx, id)
	}
	if lastVersion != 0 && lastVersion == viewed.Version {
		err = st.heartbeat(lastVersion)
	} else {
		err = st.snapshot(viewed)
	}
	if err != nil {
		return err
	}

	silence := time.NewTimer(heartbeatInterval)
	defer silence.Stop()
	for {
		var gone bool
		before := st.sent
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.stopping:
			return nil
		case <-changed:
			gone, err = st.update(ctx)
		case <-silence.C:
			gone, err = st.check(ctx)
		}
		if err != nil {
			return err
		}
		if gone {
			return nil
		}
		// Only a message breaks the silence. A wake-up that found nothing
		// new leaves the heartbeat due when it was, or wake-ups arriving
		// often enough would hold it off for good.
		if st.sent != before {
			silence.Reset(heartbeatInterval)
		}
	}
}

// update sends the game if it has moved on from what the person holds. It
// reports whether the game is gone, which ends the stream.
func (st *stream) update(ctx context.Context) (gone bool, err error) {
	viewed, err := st.view(ctx)
	if errors.Is(err, storage.ErrNoGame) {
		return true, st.sink.Deleted()
	}
	if err != nil {
		return false, err
	}
	if viewed.Version <= st.held {
		return false, nil
	}
	return false, st.snapshot(viewed)
}

// check is what a stream does after a silence: it sends the game if a change
// went unannounced, and a heartbeat if there was none.
func (st *stream) check(ctx context.Context) (gone bool, err error) {
	version, err := read(ctx, func(ctx context.Context) (int64, error) {
		return st.games.Version(ctx, st.id)
	})
	if err != nil && !errors.Is(err, storage.ErrNoGame) {
		return false, err
	}
	if err != nil || version > st.held {
		before := st.sent
		gone, err = st.update(ctx)
		if gone || err != nil || st.sent != before {
			return gone, err
		}
		// The game read whole is no newer than what the person holds, so
		// there is nothing to send but the sign of life that was due.
	}
	return false, st.heartbeat(st.held)
}

func (st *stream) view(ctx context.Context) (gameservice.Viewed, error) {
	return read(ctx, func(ctx context.Context) (gameservice.Viewed, error) {
		return st.games.View(ctx, st.id, st.player)
	})
}

func (st *stream) snapshot(viewed gameservice.Viewed) error {
	if err := st.sink.Snapshot(viewed); err != nil {
		return err
	}
	st.held = viewed.Version
	st.sent++
	return nil
}

func (st *stream) heartbeat(version int64) error {
	if err := st.sink.Heartbeat(version); err != nil {
		return err
	}
	st.held = version
	st.sent++
	return nil
}

// read runs one read of the database within readTimeout.
func read[T any](ctx context.Context, query func(context.Context) (T, error)) (T, error) {
	limited, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	value, err := query(limited)
	if err != nil && ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) &&
		(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		return value, fmt.Errorf("%w: %w", ErrReadTimeout, err)
	}
	return value, err
}
