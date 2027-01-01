// Package userstream follows one person's account and waiting games: it
// decides what a stream of them sends and when. It knows nothing of the transport; the API
// gives it somewhere to send and turns what it sends into messages.
package userstream

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"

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
	notifier Notifier
	permits  *liveness.Permits
	player   engine.PlayerID
	sink     Sink
	// held names the list the person holds: the one they said they had,
	// then the latest sent.
	held string
	// account is the account last sent. The person holds it.
	account storage.Account
}

// Run sends player's account and then their waiting games to sink, and
// each again whenever it changes, until ctx ends, the server stops or
// something fails. lastToken names the list the person already holds, or is
// empty. The account has no token: it is a few bytes, and is sent at every
// opening.
//
// It returns nil when the server stopped, and ctx's error when ctx ended.
func (s *Streams) Run(ctx context.Context, player engine.PlayerID, lastToken string, sink Sink) error {
	return liveness.Follow(ctx, s.stopping, &stream{
		games: s.games, accounts: s.accounts, notifier: s.notifier, permits: s.permits,
		player: player, sink: sink, held: lastToken,
	})
}

func (st *stream) Watch() (<-chan struct{}, func(), error) {
	changed, stop := st.notifier.WatchUser(st.player)
	return changed, stop, nil
}

// Open sends the account, and then the list or, to someone who holds it
// already, a heartbeat. No list has the empty token, so someone who holds
// nothing is sent the list, even an empty one.
func (st *stream) Open(ctx context.Context) (liveness.Outcome, error) {
	account, err := st.readAccount(ctx)
	if err != nil {
		return liveness.Quiet, err
	}
	if err := st.sendAccount(account); err != nil {
		return liveness.Quiet, err
	}
	sent, err := st.updateList(ctx)
	if err != nil {
		return liveness.Quiet, err
	}
	if !sent {
		if err := st.sink.Heartbeat(st.held); err != nil {
			return liveness.Quiet, err
		}
	}
	return liveness.Sent, nil
}

// Changed sends the list and the account, each only if it changed.
func (st *stream) Changed(ctx context.Context) (liveness.Outcome, error) {
	listSent, err := st.updateList(ctx)
	if err != nil {
		return liveness.Quiet, err
	}
	account, err := st.readAccount(ctx)
	if err != nil {
		return liveness.Quiet, err
	}
	if account != st.account {
		return liveness.Sent, st.sendAccount(account)
	}
	if listSent {
		return liveness.Sent, nil
	}
	return liveness.Quiet, nil
}

// Silent finds a change that went unannounced. A list and account that have
// not changed are answered with the sign of life due.
func (st *stream) Silent(ctx context.Context) (liveness.Outcome, error) {
	outcome, err := st.Changed(ctx)
	if err != nil || outcome == liveness.Sent {
		return outcome, err
	}
	return liveness.Sent, st.sink.Heartbeat(st.held)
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
	return nil
}

// updateList reads the list and sends it if it is not the one the person
// holds. It reports whether it sent it.
func (st *stream) updateList(ctx context.Context) (sent bool, err error) {
	games, err := liveness.Read(ctx, st.permits, func(ctx context.Context) ([]storage.GameID, error) {
		return st.games.WaitingGames(ctx, st.player)
	})
	if err != nil {
		return false, err
	}
	token := tokenOf(games)
	if token == st.held {
		return false, nil
	}
	if err := st.sink.Waiting(games, token); err != nil {
		return false, err
	}
	st.held = token
	return true, nil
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
