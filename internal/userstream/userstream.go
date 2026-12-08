// Package userstream follows one person's waiting games: it decides what a
// stream of them sends and when. It knows nothing of the transport; the API
// gives it somewhere to send and turns what it sends into messages.
package userstream

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// Games reads the games waiting on a person. The game service is one.
type Games interface {
	// WaitingGames returns the games waiting on player, the first being the
	// one to go to next.
	WaitingGames(ctx context.Context, player engine.PlayerID) ([]storage.GameID, error)
}

// A Notifier wakes a stream when its person's waiting games may have
// changed.
type Notifier interface {
	// WatchUser returns a channel that receives whenever the games waiting
	// on the user may have changed, and a function that ends the watch.
	WatchUser(id engine.PlayerID) (changed <-chan struct{}, stop func())
}

// A Sink is where a stream sends. An error from it ends the stream.
type Sink interface {
	// Waiting sends the whole list as it now stands. token names this list:
	// the same games in the same order always have the same token.
	Waiting(games []storage.GameID, token string) error
	// Heartbeat says the stream is alive and the list is still the one
	// token names.
	Heartbeat(token string) error
}

// Streams opens streams of waiting games.
type Streams struct {
	games    Games
	notifier Notifier
	stopping <-chan struct{}
}

// New returns what opens streams. Closing stopping ends every open stream,
// so that its page connects again at once; nil never does.
func New(games Games, notifier Notifier, stopping <-chan struct{}) *Streams {
	return &Streams{games: games, notifier: notifier, stopping: stopping}
}

// A stream is one person following their waiting games.
type stream struct {
	games  Games
	player engine.PlayerID
	sink   Sink
	// held names the list the person holds: the one they said they had,
	// then the latest sent.
	held string
	// sent counts the messages sent.
	sent int
}

// Run sends player's waiting games to sink, now and whenever the list
// changes, until ctx ends, the server stops or something fails. lastToken
// names the list the person already holds, or is empty.
//
// It returns nil when the server stopped, and ctx's error when ctx ended.
func (s *Streams) Run(ctx context.Context, player engine.PlayerID, lastToken string, sink Sink) error {
	select {
	case <-s.stopping:
		// Ending this stream cleanly would have the page open another at
		// once, on a server that is leaving.
		return liveness.ErrStopping
	default:
	}

	// Watch before reading, so that a change that commits between the two
	// still wakes the stream.
	changed, stop := s.notifier.WatchUser(player)
	defer stop()

	// No list has the empty token, so someone who holds nothing is sent the
	// list, even an empty one.
	st := &stream{games: s.games, player: player, sink: sink, held: lastToken}
	if err := st.update(ctx); err != nil {
		return err
	}
	if st.sent == 0 {
		if err := st.heartbeat(); err != nil {
			return err
		}
	}

	silence := time.NewTimer(liveness.HeartbeatInterval)
	defer silence.Stop()
	for {
		before := st.sent
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.stopping:
			return nil
		case <-changed:
			if err := st.update(ctx); err != nil {
				return err
			}
		case <-silence.C:
			// A change that went unannounced is found here, and a list
			// that has not changed is answered with the sign of life due.
			if err := st.update(ctx); err != nil {
				return err
			}
			if st.sent == before {
				if err := st.heartbeat(); err != nil {
					return err
				}
			}
		}
		// Only a message breaks the silence. A wake-up that found nothing
		// new leaves the heartbeat due when it was, or wake-ups arriving
		// often enough would hold it off for good.
		if st.sent != before {
			silence.Reset(liveness.HeartbeatInterval)
		}
	}
}

// update reads the list and sends it if it is not the one the person holds.
func (st *stream) update(ctx context.Context) error {
	games, err := liveness.Read(ctx, func(ctx context.Context) ([]storage.GameID, error) {
		return st.games.WaitingGames(ctx, st.player)
	})
	if err != nil {
		return err
	}
	token := tokenOf(games)
	if token == st.held {
		return nil
	}
	if err := st.sink.Waiting(games, token); err != nil {
		return err
	}
	st.held = token
	st.sent++
	return nil
}

func (st *stream) heartbeat() error {
	if err := st.sink.Heartbeat(st.held); err != nil {
		return err
	}
	st.sent++
	return nil
}

// tokenOf names a list by its content, so that no count of its changes need
// be stored: two lists have one token only if they hold the same games in
// the same order. It is never empty, which a caller that holds nothing
// sends.
func tokenOf(games []storage.GameID) string {
	hash := sha256.New()
	var id [8]byte
	for _, game := range games {
		binary.BigEndian.PutUint64(id[:], uint64(game))
		hash.Write(id[:])
	}
	// Half the hash is ample to tell one person's lists apart.
	return hex.EncodeToString(hash.Sum(nil)[:16])
}
