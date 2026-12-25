// Package userstream follows one person's account and waiting games: it
// decides what a stream of them sends and when. It knows nothing of the transport; the API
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

// Accounts reads a person's account. The account service is one.
type Accounts interface {
	Get(ctx context.Context, player engine.PlayerID) (storage.Account, error)
}

// A Notifier wakes a stream when its person's waiting games or account may
// have changed.
type Notifier interface {
	// WatchUser returns a channel that receives whenever the games waiting
	// on the user or the user's account may have changed, and a function
	// that ends the watch.
	WatchUser(id engine.PlayerID) (changed <-chan struct{}, stop func())
}

// A Sink is where a stream sends. An error from it ends the stream.
type Sink interface {
	// Account sends the person's account as it now stands.
	Account(account storage.Account) error
	// Waiting sends the whole list as it now stands. token names this list:
	// the same games in the same order always have the same token.
	Waiting(games []storage.GameID, token string) error
	// Heartbeat says the stream is alive and the list is still the one
	// token names.
	Heartbeat(token string) error
}

// Streams opens streams of accounts and waiting games.
type Streams struct {
	games    Games
	accounts Accounts
	notifier Notifier
	permits  *liveness.Permits
	stopping <-chan struct{}
}

// New returns what opens streams, whose reads take permits. Closing stopping ends every open stream,
// so that its page connects again at once; nil never does.
func New(games Games, accounts Accounts, notifier Notifier, permits *liveness.Permits, stopping <-chan struct{}) *Streams {
	return &Streams{games: games, accounts: accounts, notifier: notifier, permits: permits, stopping: stopping}
}

// A stream is one person following their account and waiting games.
type stream struct {
	games    Games
	accounts Accounts
	permits  *liveness.Permits
	player   engine.PlayerID
	sink     Sink
	// held names the list the person holds: the one they said they had,
	// then the latest sent.
	held string
	// account is the account last sent. The person holds it.
	account storage.Account
	// sent counts the messages sent.
	sent int
}

// Run sends player's account and then their waiting games to sink, and
// each again whenever it changes, until ctx ends, the server stops or
// something fails. lastToken names the list the person already holds, or is
// empty. The account has no token: it is a few bytes, and is sent at every
// opening.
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
	st := &stream{games: s.games, accounts: s.accounts, permits: s.permits, player: player, sink: sink, held: lastToken}
	account, err := st.readAccount(ctx)
	if err != nil {
		return err
	}
	if err := st.sendAccount(account); err != nil {
		return err
	}
	opened := st.sent
	if err := st.update(ctx); err != nil {
		return err
	}
	if st.sent == opened {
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
			if err := st.updateAll(ctx); err != nil {
				return err
			}
		case <-silence.C:
			// A change that went unannounced is found here, and a list and
			// account that have not changed are answered with the sign of
			// life due.
			if err := st.updateAll(ctx); err != nil {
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

// updateAll sends the list and the account, each only if it changed.
func (st *stream) updateAll(ctx context.Context) error {
	if err := st.update(ctx); err != nil {
		return err
	}
	account, err := st.readAccount(ctx)
	if err != nil {
		return err
	}
	if account == st.account {
		return nil
	}
	return st.sendAccount(account)
}

func (st *stream) readAccount(ctx context.Context) (storage.Account, error) {
	return liveness.Read(ctx, st.permits, func(ctx context.Context) (storage.Account, error) {
		return st.accounts.Get(ctx, st.player)
	})
}

func (st *stream) sendAccount(account storage.Account) error {
	if err := st.sink.Account(account); err != nil {
		return err
	}
	st.account = account
	st.sent++
	return nil
}

// update reads the list and sends it if it is not the one the person holds.
func (st *stream) update(ctx context.Context) error {
	games, err := liveness.Read(ctx, st.permits, func(ctx context.Context) ([]storage.GameID, error) {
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
