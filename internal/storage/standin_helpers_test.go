//go:build integration

package storage_test

import (
	"cmp"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// standInKey names one stand-in row of any of the three tables. Trick is 0
// for a bid and a choice of trump.
type standInKey struct {
	Kind               string // "bid", "play" or "trump"
	Round, Trick, Seat int
}

// readStandIns returns the stand-in rows stored for a game, from all three
// tables.
func readStandIns(t tb, tx pgx.Tx, id storage.GameID) map[standInKey]bool {
	out := map[standInKey]bool{}
	read := func(kind, sql string, withTrick bool) {
		rows, err := tx.Query(t.Context(), sql, id)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		defer rows.Close()
		for rows.Next() {
			var k standInKey
			k.Kind = kind
			dest := []any{&k.Round, &k.Seat}
			if withTrick {
				dest = []any{&k.Round, &k.Trick, &k.Seat}
			}
			if err := rows.Scan(dest...); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			out[k] = true
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	read("bid", "SELECT round, seat FROM stand_in_bids WHERE game_id = $1", false)
	read("play", "SELECT round, trick, seat FROM stand_in_plays WHERE game_id = $1", true)
	read("trump", "SELECT round, seat FROM stand_in_trumps WHERE game_id = $1", false)
	return out
}

func countKind(rows map[standInKey]bool, kind string) int {
	n := 0
	for k := range rows {
		if k.Kind == kind {
			n++
		}
	}
	return n
}

func seatsIn(t tb, state engine.State) [engine.Seats]engine.Occupant {
	switch s := state.(type) {
	case engine.Bidding:
		return s.Seats
	case engine.TrumpSelection:
		return s.Seats
	case engine.Playing:
		return s.Seats
	case engine.Finished:
		return s.Seats
	case engine.Abandoned:
		return s.Seats
	case engine.Pregame:
	}
	t.Fatalf("no seats in %T", state)
	return [engine.Seats]engine.Occupant{}
}

// seatOfUser returns the seat that belongs to the player, whether they sit in
// it or an AI is playing it for them.
func seatOfUser(t tb, state engine.State, p engine.PlayerID) engine.Seat {
	for i, o := range seatsIn(t, state) {
		switch o := o.(type) {
		case engine.Human:
			if o.Player == p {
				return engine.Seat(i)
			}
		case engine.AI:
			if o.Original.Player == p {
				return engine.Seat(i)
			}
		}
	}
	t.Fatalf("player %d has no seat in %+v", p, state)
	return 0
}

// nextMove describes the move due in a state, and says whether the seat that
// makes it is held by a stand-in: an AI whose Original.Player is not zero.
func nextMove(t tb, state engine.State) (standInKey, bool) {
	seat, ok := engine.ToAct(state)
	if !ok {
		t.Fatalf("no move is due in %+v", state)
	}
	ai, isAI := seatsIn(t, state)[seat].(engine.AI)
	away := isAI && ai.Original.Player != 0
	switch s := state.(type) {
	case engine.Bidding:
		return standInKey{"bid", s.Number, 0, int(seat)}, away
	case engine.TrumpSelection:
		return standInKey{"trump", s.Number, 0, int(seat)}, away
	case engine.Playing:
		return standInKey{"play", s.Number, len(s.Tricks) + 1, int(seat)}, away
	case engine.Pregame, engine.Finished, engine.Abandoned:
	}
	t.Fatalf("a move is due in %T", state)
	return standInKey{}, false
}

// siGame is a stored game played by random legal moves. It keeps its own
// record of which moves were made by a stand-in, taken from the state before
// each move.
type siGame struct {
	*table
	want map[standInKey]bool
	rng  *rand.Rand
}

func newSIGame(t tb, tx pgx.Tx, n, humans int) (*siGame, []engine.PlayerID) {
	h, users := startedTable(t, tx, seedFrom(n), humans)
	return &siGame{table: h, want: map[standInKey]bool{}, rng: rand.New(rand.NewPCG(uint64(n), 99))}, users
}

func (g *siGame) leave(p engine.PlayerID) { g.must(p, engine.Leave{StandIn: standIn}) }
func (g *siGame) back(p engine.PlayerID)  { g.must(p, engine.TakeSeatBack{}) }

// step makes one random legal move and records it if a stand-in made it.
func (g *siGame) step() {
	seat, ok := engine.ToAct(g.g.State)
	if !ok {
		g.t.Fatalf("no move is due in %+v", g.g.State)
	}
	key, away := nextMove(g.t, g.g.State)
	legal := engine.LegalActions(g.g.State)
	if len(legal) == 0 {
		g.t.Fatalf("seat %d has no legal action", seat)
	}
	after, events, err := engine.Apply(g.g.State, seat, legal[g.rng.IntN(len(legal))])
	if err != nil {
		g.t.Fatalf("seat %d refused a legal action: %v", seat, err)
	}
	saved, err := storage.Save(g.t.Context(), g.tx, g.g, after, events, time.Now())
	if err != nil {
		g.t.Fatalf("saving %+v: %v", events, err)
	}
	g.g = saved
	if away {
		g.want[key] = true
	}
}

// until makes moves until done holds of the state, which is tested before
// each move. It fails if that takes more than limit moves.
func (g *siGame) until(limit int, what string, done func(engine.State) bool) {
	for range limit {
		if done(g.g.State) {
			return
		}
		g.step()
	}
	if !done(g.g.State) {
		g.t.Fatalf("%s did not happen in %d moves", what, limit)
	}
}

func isFinishedState(s engine.State) bool { _, ok := s.(engine.Finished); return ok }

// toEnd plays the game to its end and requires the stored game to load as the
// one played.
func (g *siGame) toEnd() {
	g.until(5000, "the end of the game", isFinishedState)
	loaded, err := storage.Load(g.t.Context(), g.tx, g.g.ID)
	if err != nil {
		g.t.Fatalf("loading the finished game: %v", err)
	}
	g.g = loaded
}

func (g *siGame) stored() map[standInKey]bool { return readStandIns(g.t, g.tx, g.g.ID) }

// requireRecorded requires the stored stand-in rows to be exactly the moves
// recorded as made by a stand-in.
func (g *siGame) requireRecorded() {
	got := g.stored()
	if !maps.Equal(got, g.want) {
		var missing, extra []standInKey
		for k := range g.want {
			if !got[k] {
				missing = append(missing, k)
			}
		}
		for k := range got {
			if !g.want[k] {
				extra = append(extra, k)
			}
		}
		g.t.Fatalf("stand-in rows differ from the stand-in moves: %d stored, %d moves; missing %v; extra %v",
			len(got), len(g.want), sorted(missing), sorted(extra))
	}
}

func sorted(keys []standInKey) []standInKey {
	slices.SortFunc(keys, func(a, b standInKey) int {
		for _, d := range []int{
			cmp.Compare(a.Kind, b.Kind), a.Round - b.Round, a.Trick - b.Trick, a.Seat - b.Seat,
		} {
			if d != 0 {
				return d
			}
		}
		return 0
	})
	if len(keys) > 10 {
		keys = keys[:10]
	}
	return keys
}

// withAllKinds leaves every human but the first, then plays until the game
// has a stand-in row in each of the three tables.
func withAllKinds(t tb, tx pgx.Tx, n int) *siGame {
	g, users := newSIGame(t, tx, n, 4)
	for _, u := range users[1:] {
		g.leave(u)
	}
	g.until(3000, "a stand-in row in every table", func(engine.State) bool {
		rows := g.stored()
		return countKind(rows, "bid") > 0 && countKind(rows, "play") > 0 && countKind(rows, "trump") > 0
	})
	return g
}
