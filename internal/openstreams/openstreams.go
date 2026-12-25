// Package openstreams keeps the one list of the streams a server process
// holds open. It counts them, to limit how many one user and one network
// address may have, and it ends those whose session has ended.
//
// The end of a session is announced, and every session on the list is also
// looked at now and then, for an announcement that was lost and for a
// session that ran out by itself.
package openstreams

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

const (
	// CheckInterval is the time between two looks at every session on the
	// list. It bounds how long a stream outlives its session when nothing
	// announced the end.
	CheckInterval = 5 * time.Minute
	// RetryInterval is how long after a failed check its sessions are looked
	// at again.
	RetryInterval = 10 * time.Second
	// CheckTimeout is how long one check's query may take.
	CheckTimeout = 3 * time.Second
)

var (
	// ErrUserFull: the user has as many streams open as they may.
	ErrUserFull = errors.New("the user has too many streams open")
	// ErrAddressFull: the network address has as many streams open as it may.
	ErrAddressFull = errors.New("the network address has too many streams open")
	// ErrSessionEnded is the cause a stream's context ends with when its
	// session has ended.
	ErrSessionEnded = errors.New("the stream's session has ended")
)

// Sessions says which sessions have ended. auth.Service does.
type Sessions interface {
	// Ended returns those of the sessions that have ended by now. An error
	// means the answer is not known for any of them.
	Ended(ctx context.Context, sessions []storage.TokenHash, now time.Time) ([]storage.TokenHash, error)
}

// Ends brings the news that sessions have ended. notify.Postgres does.
type Ends interface {
	// WatchSessions returns a channel that receives when a session may have
	// ended, a function that returns the users whose it was since it was last
	// called, with all set when news may have been missed, and a function
	// that ends the watch.
	WatchSessions() (woken <-chan struct{}, take func() (users []engine.PlayerID, all bool), stop func())
}

// A Stream is what the list knows of an open stream.
type Stream struct {
	User    engine.PlayerID
	Session storage.TokenHash
	// Address is what the caller's network address is counted under.
	Address string
}

// A List holds the open streams of this process. Create one with New. Every
// method is safe for use by several goroutines.
type List struct {
	sessions Sessions
	ends     Ends
	log      *slog.Logger
	// joined wakes Run when a stream joins. It holds one wake-up: due says
	// which sessions are meant.
	joined chan struct{}

	// mu guards what follows. It is never held during a query.
	mu        sync.Mutex
	users     map[engine.PlayerID]int
	addresses map[string]int
	open      map[storage.TokenHash]*session
}

// A session is one that has streams open. One with none is not on the list,
// so memory does not grow with every session ever seen.
type session struct {
	user    engine.PlayerID
	streams map[*entry]struct{}
	// due is when the session is next looked at outside the timed checks; the
	// zero time is never.
	due time.Time
}

type entry struct {
	end context.CancelCauseFunc
}

// New returns an empty list. It ends no stream until Run runs.
func New(sessions Sessions, ends Ends, log *slog.Logger) *List {
	return &List{
		sessions:  sessions,
		ends:      ends,
		log:       log,
		joined:    make(chan struct{}, 1),
		users:     map[engine.PlayerID]int{},
		addresses: map[string]int{},
		open:      map[storage.TokenHash]*session{},
	}
}

// Open puts a stream on the list, or returns ErrUserFull when its user has
// perUser open, or ErrAddressFull when its address has perAddress. A refused
// stream is not counted.
//
// The stream must run with the context returned, which ends with the cause
// ErrSessionEnded when its session has ended. The caller must call leave
// once, when the stream has ended.
//
// The session is looked at once more now that the stream is listed: its end
// may have been announced since the request was authenticated, when nothing
// here was listening for it.
func (l *List) Open(ctx context.Context, stream Stream, perUser, perAddress int) (streamCtx context.Context, leave func(), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.users[stream.User] >= perUser {
		return nil, nil, ErrUserFull
	}
	if l.addresses[stream.Address] >= perAddress {
		return nil, nil, ErrAddressFull
	}
	l.users[stream.User]++
	l.addresses[stream.Address]++
	s := l.open[stream.Session]
	if s == nil {
		s = &session{user: stream.User, streams: map[*entry]struct{}{}}
		l.open[stream.Session] = s
	}
	streamCtx, end := context.WithCancelCause(ctx)
	e := &entry{end: end}
	s.streams[e] = struct{}{}
	s.due = time.Now()
	select {
	case l.joined <- struct{}{}:
	default:
	}
	return streamCtx, func() { l.leave(stream, e) }, nil
}

func (l *List) leave(stream Stream, e *entry) {
	// Frees what the context holds. It has a cause already if its session
	// ended.
	e.end(nil)
	l.mu.Lock()
	defer l.mu.Unlock()
	decrement(l.users, stream.User)
	decrement(l.addresses, stream.Address)
	s := l.open[stream.Session]
	delete(s.streams, e)
	if len(s.streams) == 0 {
		delete(l.open, stream.Session)
	}
}

// decrement takes one from the key's count. A key that holds none is absent.
func decrement[K comparable](counts map[K]int, key K) {
	counts[key]--
	if counts[key] == 0 {
		delete(counts, key)
	}
}

// Run ends the streams whose session has ended, until ctx ends.
func (l *List) Run(ctx context.Context) {
	// Watching begins before the first look at the list, so that an end
	// announced between the two is not missed.
	woken, take, stop := l.ends.WatchSessions()
	defer stop()
	timed := time.NewTicker(CheckInterval)
	defer timed.Stop()
	for ctx.Err() == nil {
		l.step(ctx, woken, take, timed.C)
	}
}

// step waits until there may be a session to look at, and looks at those that
// are due. A panic ends the step alone: if it ended Run, nothing would show
// that streams had begun to outlive their sessions.
func (l *List) step(ctx context.Context, woken <-chan struct{}, take func() ([]engine.PlayerID, bool), timed <-chan time.Time) {
	defer func() {
		if panicked := recover(); panicked != nil {
			l.log.ErrorContext(ctx, "checking the sessions of open streams panicked",
				"panic", fmt.Sprint(panicked), "stack", string(debug.Stack()))
		}
	}()

	var due <-chan time.Time
	if at, waiting := l.nextDue(); waiting {
		due = time.After(time.Until(at))
	}
	select {
	case <-ctx.Done():
		return
	case <-woken:
		users, all := take()
		l.makeDue(time.Now(), users, all)
	case <-timed:
		l.makeDue(time.Now(), nil, true)
	case <-l.joined:
	case <-due:
	}
	l.check(ctx, time.Now())
}

// check looks at the sessions due by now, in one query, and ends the streams
// of those that have ended. When it cannot tell, it ends none and has the
// same sessions looked at again after RetryInterval.
func (l *List) check(ctx context.Context, now time.Time) {
	checking := l.takeDue(now)
	if len(checking) == 0 {
		return
	}
	answered := false
	// Deferred, so that a check that panics is made again too.
	defer func() {
		if !answered {
			l.retry(checking, time.Now().Add(RetryInterval))
		}
	}()

	limited, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	ended, err := l.sessions.Ended(limited, checking, now)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		l.log.WarnContext(ctx, "checking the sessions of open streams", "error", err)
		return
	}
	answered = true
	l.end(ended)
}

// nextDue returns when a session is next due outside the timed checks, if one
// is.
func (l *List) nextDue() (at time.Time, waiting bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.open {
		if !s.due.IsZero() && (at.IsZero() || s.due.Before(at)) {
			at = s.due
		}
	}
	return at, !at.IsZero()
}

// makeDue makes the sessions of the users due now, or with all every session.
func (l *List) makeDue(now time.Time, users []engine.PlayerID, all bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.open {
		if all || slices.Contains(users, s.user) {
			s.due = now
		}
	}
}

// takeDue returns the sessions due by now, which are then due no more.
func (l *List) takeDue(now time.Time) []storage.TokenHash {
	l.mu.Lock()
	defer l.mu.Unlock()
	var due []storage.TokenHash
	for hash, s := range l.open {
		if !s.due.IsZero() && !s.due.After(now) {
			s.due = time.Time{}
			due = append(due, hash)
		}
	}
	return due
}

// retry makes the sessions due at the instant, but for one made due since,
// which is looked at sooner.
func (l *List) retry(sessions []storage.TokenHash, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, hash := range sessions {
		if s := l.open[hash]; s != nil && s.due.IsZero() {
			s.due = at
		}
	}
}

// end ends the streams of the sessions. Each leaves the list as it returns.
func (l *List) end(sessions []storage.TokenHash) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, hash := range sessions {
		if s := l.open[hash]; s != nil {
			for e := range s.streams {
				e.end(ErrSessionEnded)
			}
		}
	}
}
