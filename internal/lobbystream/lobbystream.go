// Package lobbystream decides what a stream of the lobby's lists sends and
// when. One hub in each server process reads the games for every lobby
// stream it holds, and each stream divides that one read for its own
// person. It knows nothing of the transport; the API gives a stream
// somewhere to send and turns what it sends into messages.
package lobbystream

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// Gap is the least time between two reads of the games. A burst of changes
// costs one read, and no stream is sent more than one update a second.
const Gap = time.Second

// MaxListed is the most games a person is sent to join, and the most to
// watch. Every change sends the lists again to every lobby open, so without
// it the cost of one would grow with the number of games. The person's own
// games need none: the limit on live games bounds them.
const MaxListed = 200

// Games reads the games the lobby lists. The game service is one.
type Games interface {
	// LobbyGames returns every game not yet started and every game in
	// progress, newest first.
	LobbyGames(ctx context.Context) ([]storage.ListedGame, error)
}

// A Notifier wakes the hub when the lobby's lists may have changed.
type Notifier interface {
	// WatchLobby returns a channel that receives whenever the lists may
	// have changed, and a function that ends the watch.
	WatchLobby() (changed <-chan struct{}, stop func())
}

// A Sink is where a stream sends. An error from it ends the stream.
type Sink interface {
	// Lists sends the lists as they now stand. token names them, for this
	// person.
	Lists(lists Lists, token string) error
	// Heartbeat says the stream is alive and the lists are still the ones
	// token names.
	Heartbeat(token string) error
}

// Lists are the games divided for one person. Each list is newest first.
// ToJoin and ToWatch hold the newest MaxListed at most; the totals count
// every game.
type Lists struct {
	// Mine holds the games the person is seated in, and the games in
	// progress whose seat they left and may take back.
	Mine []Entry
	// ToJoin holds the games not yet started with a seat the person may
	// take.
	ToJoin []Entry
	// ToWatch holds the games in progress the person has no seat in.
	ToWatch []Entry
	// ToJoinTotal and ToWatchTotal count the games to join and to watch.
	ToJoinTotal, ToWatchTotal int
	// FreeSeatsTotal counts the seats nobody holds in the games to join. An
	// AI player's seat is not one.
	FreeSeatsTotal int
}

// Entry is one game in a list.
type Entry struct {
	Game storage.ListedGame
	// Join says how the person may take a seat. It is set only in ToJoin.
	Join engine.JoinOption
}

// errReadPanicked fails a read that panicked. The hub goes on, and the next
// read may succeed.
var errReadPanicked = errors.New("a read of the lobby's games panicked")

// errHubPanicked ends every stream when the hub itself has failed.
var errHubPanicked = errors.New("the lobby's hub stopped after a panic")

// Hub reads the games for every lobby stream of this process. Run must be
// running for a stream to be sent anything.
type Hub struct {
	games    Games
	notifier Notifier
	permits  *liveness.Permits
	stopping <-chan struct{}
	log      *slog.Logger
	// joined holds a wake-up for Run when a stream has joined and no read
	// it may take is done or under way. Run then reads at once, without
	// waiting out the gap: nobody holding a stream has been sent a read
	// that it could follow too closely.
	joined chan struct{}

	mu      sync.Mutex
	members map[*member]struct{}
	// begun counts the reads begun.
	begun uint64
	// owed is set when a stream has joined with no trusted read done or
	// under way, until the next read begins. It, and not a wake-up on
	// joined, says whether a read is owed at once: a wake-up may outlive
	// the read that served it.
	owed bool
	// trusted is the number of the first read that began after the hub
	// last held no stream. While it holds none it heeds no announcement,
	// so an earlier read may miss a change; from this one on, every change
	// is in the latest read or brings another.
	trusted uint64
	// latest is the read finished most recently.
	latest reading
	// closed is set when Run has returned, and is what every stream then
	// ends with.
	closed error
}

// reading is the outcome of one read of the games.
type reading struct {
	// n numbers the read from 1. It is zero before the first.
	n     uint64
	games []storage.ListedGame
	// digests names each game by all that the lists show of it.
	digests map[storage.GameID][sha256.Size]byte
	err     error
}

// member is one stream the hub holds.
type member struct {
	// wake holds a wake-up when a read has finished.
	wake chan struct{}
	// need is the number of the first read the stream may take: the hub's
	// trusted read when it joined.
	need uint64
	// seen is the number of the latest read the stream has taken.
	seen uint64
}

// New returns a hub, whose reads take permits. Closing stopping ends every open stream, so that its
// page connects again at once; nil never does.
func New(games Games, notifier Notifier, permits *liveness.Permits, stopping <-chan struct{}, log *slog.Logger) *Hub {
	return &Hub{
		games:    games,
		notifier: notifier,
		permits:  permits,
		stopping: stopping,
		log:      log,
		joined:   make(chan struct{}, 1),
		members:  map[*member]struct{}{},
		trusted:  1,
	}
}

// Run reads the games whenever a change may have altered the lists, after
// ten seconds without a read, which is what finds a change whose
// announcement was lost, and when a stream joins that has no read to take.
// Reads for a change begin at least Gap apart. While it holds no stream it
// reads nothing. It returns when ctx ends, and every stream open then or
// later ends too.
func (h *Hub) Run(ctx context.Context) {
	ended := liveness.ErrStopping
	defer func() {
		if panicked := recover(); panicked != nil {
			h.log.ErrorContext(ctx, "the lobby's hub panicked",
				"panic", fmt.Sprint(panicked), "stack", string(debug.Stack()))
			ended = errHubPanicked
		}
		h.close(ended)
	}()

	// Watch before the first read, so that a change that commits after a
	// read begins always brings another.
	changed, stop := h.notifier.WatchLobby()
	defer stop()

	refresh := time.NewTimer(liveness.HeartbeatInterval)
	refresh.Stop()
	defer refresh.Stop()
	var last time.Time
	for {
		joined := false
		select {
		case <-ctx.Done():
			return
		case <-h.joined:
			joined = true
		case <-changed:
		case <-refresh.C:
		}
		urgent := h.isOwed()
		if joined && !urgent {
			// The stream that joined was served by a read begun since.
			continue
		}
		if !urgent && !last.IsZero() {
			if wait := time.Until(last.Add(Gap)); wait > 0 {
				timer := time.NewTimer(wait)
				for waiting := true; waiting; {
					select {
					case <-ctx.Done():
						timer.Stop()
						return
					case <-h.joined:
						// A stream waits with nothing to take: the read it
						// needs serves the change too.
						if h.isOwed() {
							timer.Stop()
							waiting = false
						}
					case <-timer.C:
						waiting = false
					}
				}
			}
		}
		// What woke the hub until now is answered by the read about to
		// begin.
		drain(h.joined)
		drain(changed)
		n, held := h.begin()
		if !held {
			// Nobody to read for. The refresh is left stopped, so an idle
			// server reads nothing.
			continue
		}
		last = time.Now()
		r := h.read(ctx)
		if ctx.Err() != nil {
			return
		}
		r.n = n
		h.finish(r)
		refresh.Reset(liveness.HeartbeatInterval)
	}
}

// read reads the games and names each. A panic fails this read alone, as an
// error would, so that one bad row does not end the lobby for good.
func (h *Hub) read(ctx context.Context) (r reading) {
	defer func() {
		if panicked := recover(); panicked != nil {
			h.log.ErrorContext(ctx, "a read of the lobby's games panicked",
				"panic", fmt.Sprint(panicked), "stack", string(debug.Stack()))
			r = reading{err: errReadPanicked}
		}
	}()
	games, err := liveness.Read(ctx, h.permits, h.games.LobbyGames)
	if err != nil {
		return reading{err: err}
	}
	digests := make(map[storage.GameID][sha256.Size]byte, len(games))
	for _, game := range games {
		digests[game.ID] = digest(game)
	}
	return reading{games: games, digests: digests}
}

// Stream sends player's lists to sink, now and whenever they change, until
// ctx ends, the server stops or something fails. lastToken names the lists
// the person already holds, or is empty.
//
// It returns nil when the server stopped, and ctx's error when ctx ended.
func (h *Hub) Stream(ctx context.Context, player engine.PlayerID, lastToken string, sink Sink) error {
	select {
	case <-h.stopping:
		// Ending this stream cleanly would have the page open another at
		// once, on a server that is leaving.
		return liveness.ErrStopping
	default:
	}
	m, err := h.join()
	if err != nil {
		return err
	}
	defer h.leave(m)

	st := &stream{player: player, sink: sink, held: lastToken}
	// The first message is the latest trusted read, at once if there is
	// one. It is the lists, or a heartbeat when the person holds them
	// already. No lists have the empty token, so someone who holds nothing
	// is sent them.
	r, err := h.await(ctx, m)
	if err != nil || r == nil {
		return h.endWith(err)
	}
	sent, err := st.update(r)
	if err != nil {
		return err
	}
	if !sent {
		if err := sink.Heartbeat(st.held); err != nil {
			return err
		}
	}

	silence := time.NewTimer(liveness.HeartbeatInterval)
	defer silence.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-h.stopping:
			return nil
		case <-m.wake:
			r, err := h.taken(m)
			if err != nil {
				return h.endWith(err)
			}
			if r == nil {
				continue
			}
			sent, err := st.update(r)
			if err != nil {
				return err
			}
			// Only a message breaks the silence. A read that found nothing
			// new leaves the heartbeat due when it was.
			if sent {
				silence.Reset(liveness.HeartbeatInterval)
			}
		case <-silence.C:
			// The hub's own reads find a change that went unannounced, so
			// the stream need only say it is alive.
			if err := sink.Heartbeat(st.held); err != nil {
				return err
			}
			silence.Reset(liveness.HeartbeatInterval)
		}
	}
}

// endWith returns what a stream ends with when the hub has ended it. The
// hub's end while the server stops is part of the stop, so the stream ends
// cleanly, as every stream does then, and its page connects again at once.
func (h *Hub) endWith(err error) error {
	if errors.Is(err, liveness.ErrStopping) {
		select {
		case <-h.stopping:
			return nil
		default:
		}
	}
	return err
}

// await waits for a read the stream has not taken. It returns nil with no
// error when the server stopped.
func (h *Hub) await(ctx context.Context, m *member) (*reading, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-h.stopping:
			return nil, nil
		case <-m.wake:
			r, err := h.taken(m)
			if err != nil || r != nil {
				return r, err
			}
		}
	}
}

// taken returns the latest read if the stream has not taken it, marking it
// taken, or nil if it has or if the stream may not take it. A read that
// failed is returned as its error, as is the hub's end.
func (h *Hub) taken(m *member) (*reading, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed != nil {
		return nil, h.closed
	}
	if h.latest.n <= m.seen || h.latest.n < m.need {
		return nil, nil
	}
	m.seen = h.latest.n
	if h.latest.err != nil {
		return nil, h.latest.err
	}
	r := h.latest
	return &r, nil
}

func (h *Hub) join() (*member, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed != nil {
		return nil, h.closed
	}
	m := &member{wake: make(chan struct{}, 1), need: h.trusted}
	h.members[m] = struct{}{}
	switch {
	case h.latest.n >= m.need && h.latest.err == nil:
		// The latest read is trusted: the stream takes it at once.
		wake(m.wake)
	case h.begun >= m.need && h.begun > h.latest.n:
		// A trusted read is under way, and the stream takes it when done.
	default:
		h.owed = true
		wake(h.joined)
	}
	return m, nil
}

func (h *Hub) isOwed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.owed
}

func (h *Hub) leave(m *member) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.members, m)
	if len(h.members) == 0 {
		// From now on the hub heeds no announcement, so no read until the
		// next is trusted.
		h.trusted = h.begun + 1
	}
}

// begin numbers a read about to begin, or reports false if the hub holds no
// stream to read for.
func (h *Hub) begin() (uint64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.members) == 0 {
		return 0, false
	}
	h.begun++
	// The read serves every stream that has joined.
	h.owed = false
	return h.begun, true
}

// finish keeps a read and wakes every stream. A failed read ends every
// stream that takes it, as a stream's own failed read would.
func (h *Hub) finish(r reading) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.latest = r
	for m := range h.members {
		wake(m.wake)
	}
}

func (h *Hub) close(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = err
	for m := range h.members {
		wake(m.wake)
	}
}

// A stream is one person following the lobby.
type stream struct {
	player engine.PlayerID
	sink   Sink
	// held names the lists the person holds: the ones they said they had,
	// then the latest sent.
	held string
}

// update sends the lists of a read unless the person holds them already.
// It reports whether it sent them.
func (st *stream) update(r *reading) (bool, error) {
	lists := divide(r.games, st.player)
	token := tokenOf(lists, r.digests)
	if token == st.held {
		return false, nil
	}
	if err := st.sink.Lists(lists, token); err != nil {
		return false, err
	}
	st.held = token
	return true, nil
}

// divide puts each game in the list it belongs in for player, or in none:
// an unstarted game that cannot be joined is listed only for those seated.
// The games come newest first, so those a full list leaves out are the oldest.
func divide(games []storage.ListedGame, player engine.PlayerID) Lists {
	var lists Lists
	for _, game := range games {
		switch {
		case holdsSeat(game.Seats, player):
			lists.Mine = append(lists.Mine, Entry{Game: game})
		case !game.Started:
			if option := engine.JoinOptionFor(game.Seats); option == engine.JoinFreeSeat || option == engine.JoinAISeat {
				lists.ToJoinTotal++
				lists.FreeSeatsTotal += freeSeats(game.Seats)
				if len(lists.ToJoin) < MaxListed {
					lists.ToJoin = append(lists.ToJoin, Entry{Game: game, Join: option})
				}
			}
		default:
			lists.ToWatchTotal++
			if len(lists.ToWatch) < MaxListed {
				lists.ToWatch = append(lists.ToWatch, Entry{Game: game})
			}
		}
	}
	return lists
}

// holdsSeat reports whether a seat is player's: one they are playing, or
// one they left and may take back.
func holdsSeat(seats [engine.Seats]engine.Occupant, player engine.PlayerID) bool {
	viewer := engine.ViewerAt(seats, player)
	_, playing := viewer.Seat()
	_, away := viewer.AwayFrom()
	return playing || away
}

// freeSeats counts the seats that hold neither a person nor an AI player.
func freeSeats(seats [engine.Seats]engine.Occupant) int {
	free := 0
	for _, occupant := range seats {
		if occupant == nil {
			free++
		}
	}
	return free
}

// digest names a game by everything the lists show of it: two games have
// one digest only if they show the same. How play stands is not listed, so
// a move does not change it.
func digest(game storage.ListedGame) [sha256.Size]byte {
	h := sha256.New()
	writeInt(h, int64(game.ID))
	writeInt(h, game.Created.UnixMicro())
	writeString(h, game.Name)
	if game.Started {
		writeInt(h, 1)
	} else {
		writeInt(h, 0)
	}
	if game.Locked {
		writeInt(h, 1)
	} else {
		writeInt(h, 0)
	}
	writeInt(h, int64(game.Host))
	for _, occupant := range game.Seats {
		switch o := occupant.(type) {
		case nil:
			writeInt(h, 0)
		case engine.Human:
			writeInt(h, 1)
			writeInt(h, int64(o.Player))
			writeString(h, game.Names[o.Player])
		case engine.AI:
			writeInt(h, 2)
			writeString(h, o.Personality)
			writeString(h, o.Difficulty)
			writeInt(h, int64(o.Original.Player))
			writeString(h, game.Names[o.Original.Player])
		}
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return sum
}

// tokenOf names one person's lists and totals by their content, so that
// nothing need be stored for it: the same ones always have the same token,
// and a change the person is not shown leaves it alone unless it moves a
// total. It is never empty, which a caller that holds nothing sends.
func tokenOf(lists Lists, digests map[storage.GameID][sha256.Size]byte) string {
	h := sha256.New()
	for _, list := range [][]Entry{lists.Mine, lists.ToJoin, lists.ToWatch} {
		// The length keeps a game from counting the same in another list.
		writeInt(h, int64(len(list)))
		for _, entry := range list {
			sum := digests[entry.Game.ID]
			h.Write(sum[:])
			writeInt(h, int64(entry.Join))
		}
	}
	writeInt(h, int64(lists.ToJoinTotal))
	writeInt(h, int64(lists.ToWatchTotal))
	writeInt(h, int64(lists.FreeSeatsTotal))
	// Half the hash is ample to tell one person's lists apart.
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func writeInt(h hash.Hash, n int64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(n))
	h.Write(b[:])
}

// writeString writes s with its length first, so that no two lists of
// strings write the same bytes.
func writeString(h hash.Hash, s string) {
	writeInt(h, int64(len(s)))
	h.Write([]byte(s))
}

// wake leaves a wake-up unless one is already waiting.
func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// drain takes a wake-up that is waiting, if there is one.
func drain(ch <-chan struct{}) {
	select {
	case <-ch:
	default:
	}
}
