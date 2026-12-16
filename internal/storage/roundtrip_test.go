//go:build integration

package storage_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestPregameChangesRoundTrip(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(1))
	u2, u3, u4 := newUser(t, tx), newUser(t, tx), newUser(t, tx)

	h.must(u2, engine.Join{})
	h.must(u3, engine.Join{})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.ChangeAI{Seat: 3, AI: reckless})
	h.must(u2, engine.SetReady{Ready: true})
	h.must(u2, engine.SetReady{Ready: false})
	h.must(host, engine.RemovePlayer{Player: u3})
	h.must(host, engine.AddAI{AI: cautious})
	// Every seat is taken, so a fourth human may take an AI player's seat.
	h.must(u4, engine.TakeAISeat{})
	h.must(u4, engine.Leave{})
	h.must(host, engine.RemoveAI{Seat: 3})
	h.must(u3, engine.Join{})
	h.must(host, engine.AddAI{AI: reckless})
	for _, u := range []engine.PlayerID{host, u2, u3} {
		h.must(u, engine.SetReady{Ready: true})
	}
	h.must(host, startGame(h.g.State))
	if h.g.State.Phase() != engine.PhaseBidding {
		t.Fatalf("started game is in phase %d, want bidding", h.g.State.Phase())
	}
}

func TestEmptyPregameRoundTrips(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(2))
	h.must(host, engine.Leave{})
	pregame, ok := h.g.State.(engine.Pregame)
	if !ok || !pregame.Empty() {
		t.Fatalf("after the last human left, the game is %+v", h.g.State)
	}
}

func drawTableAction(t *rapid.T, state engine.State, users []engine.PlayerID) engine.TableAction {
	ais := rapid.SampledFrom([]engine.AI{cautious, reckless, standIn})
	seat := engine.Seat(rapid.IntRange(0, engine.Seats-1).Draw(t, "seat"))
	switch rapid.IntRange(0, 9).Draw(t, "kind") {
	case 0:
		return engine.Join{}
	case 1:
		return engine.TakeAISeat{}
	case 2:
		return engine.Leave{StandIn: ais.Draw(t, "standin")}
	case 3:
		return engine.TakeSeatBack{}
	case 4:
		return engine.SetReady{Ready: rapid.Bool().Draw(t, "ready")}
	case 5:
		return engine.AddAI{AI: ais.Draw(t, "ai")}
	case 6:
		return engine.RemoveAI{Seat: seat}
	case 7:
		return engine.ChangeAI{Seat: seat, AI: ais.Draw(t, "ai")}
	case 8:
		return engine.RemovePlayer{Player: rapid.SampledFrom(users).Draw(t, "removed")}
	default:
		return startGame(state)
	}
}

// tryChange makes a change and ignores a refusal by the rules; anything else
// is a fault.
func tryChange(t *rapid.T, h *table, player engine.PlayerID, action engine.TableAction) {
	err := h.change(player, action)
	var refused engine.RuleError
	if err != nil && !errors.As(err, &refused) {
		t.Fatalf("player %d: %T: %v", player, action, err)
	}
}

func TestRandomTableChangesRoundTrip(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	cases := 0
	rapid.Check(t, func(t *rapid.T) {
		cases++
		h, host := newTable(t, tx, seedFrom(100+cases))
		users := []engine.PlayerID{host}
		for range 4 {
			users = append(users, newUser(t, tx))
		}
		who := rapid.SampledFrom(users)
		for range rapid.IntRange(1, 25).Draw(t, "changes") {
			tryChange(t, h, who.Draw(t, "player"), drawTableAction(t, h.g.State, users))
		}
		// Push on to a started game, so that changes after the start are
		// covered as well.
		if rapid.Bool().Draw(t, "start") {
			for range engine.Seats {
				if pregame, ok := h.g.State.(engine.Pregame); ok && !pregame.Empty() {
					tryChange(t, h, pregame.Host, engine.AddAI{AI: cautious})
				}
			}
			for _, u := range users {
				tryChange(t, h, u, engine.SetReady{Ready: true})
			}
			if pregame, ok := h.g.State.(engine.Pregame); ok && !pregame.Empty() {
				tryChange(t, h, pregame.Host, startGame(h.g.State))
			}
			for range rapid.IntRange(0, 10).Draw(t, "after start") {
				tryChange(t, h, who.Draw(t, "player"), drawTableAction(t, h.g.State, users))
			}
		}
	})
}

// requireStretchStored requires, after a stretch of play that began at the
// given version, the version to be that plus the saves made, the stored version
// to be the loaded one, and the rows to follow from the rules and the times to
// be in order.
func requireStretchStored(t *testing.T, tx pgx.Tx, h *table, from int64, ended bool) {
	t.Helper()
	if want := from + h.saves; h.g.Version != want {
		t.Fatalf("version %d after %d saves from %d, want %d", h.g.Version, h.saves, from, want)
	}
	if got := queryInt(t, tx, "SELECT version FROM games WHERE id = $1", h.g.ID); int64(got) != h.g.Version {
		t.Fatalf("stored version %d, loaded version %d", got, h.g.Version)
	}
	checkDerived(t, tx, h.g.ID)
	checkTimes(t, tx, h.g.ID, true, ended)
}

// Every move of three stretches of a game is saved and loaded back: round 1
// from the start of a new game, the last two-card round into the first
// three-card round after it, and the last round to the finish. The second and
// third begin from copies of a finished game.
func TestEveryMoveRoundTrips(t *testing.T) {
	t.Parallel()
	at := day(2022, 6, 1)
	for n := 1; n <= 3; n++ {
		t.Run(fmt.Sprintf("round 1, seed %d", n), func(t *testing.T) {
			t.Parallel()
			tx := testdb.Tx(t)
			h, _ := startedTable(t, tx, seedFrom(n), 2)
			h.playUntil(rand.New(rand.NewPCG(uint64(n), 1)), storagetest.RoundBegun(2))
			// A new game is at version 1 and every save adds one.
			requireStretchStored(t, tx, h, 1, false)
		})
	}
	t.Run("round 15 to round 17", func(t *testing.T) {
		t.Parallel()
		tx := testdb.Tx(t)
		start, _ := copied(t, tx, 15, at)
		h := tableFrom(t, tx, start)
		h.playUntil(rand.New(rand.NewPCG(15, 1)), storagetest.RoundBegun(17))
		requireStretchStored(t, tx, h, start.Version, false)
	})
	t.Run("round 26 to the finish", func(t *testing.T) {
		t.Parallel()
		tx := testdb.Tx(t)
		start, _ := copied(t, tx, 26, at)
		h := tableFrom(t, tx, start)
		h.playUntil(rand.New(rand.NewPCG(26, 1)), storagetest.Finished)

		finished, ok := h.g.State.(engine.Finished)
		if !ok {
			t.Fatalf("the game ended in %+v, want finished", h.g.State)
		}
		if len(finished.Completed) != engine.Rounds {
			t.Fatalf("a finished game has %d completed rounds, want %d", len(finished.Completed), engine.Rounds)
		}
		if got := queryInt(t, tx, "SELECT count(*) FROM round_scores WHERE game_id = $1", h.g.ID); got != engine.Rounds*engine.Seats {
			t.Fatalf("%d score rows, want %d", got, engine.Rounds*engine.Seats)
		}
		requireStretchStored(t, tx, h, start.Version, true)
	})
}

func TestLeavingAndTakingTheSeatBackRoundTrips(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Leave in each phase of a round and at the end of one.
	for _, moves := range []int{0, 2, 4, 5, 9, 57} {
		h, users := startedGameAfter(t, tx, 200+moves, moves)
		leaver := users[1]
		seat, ok := engine.SeatOf(h.g.State, leaver)
		if !ok {
			t.Fatalf("the player has no seat")
		}
		h.must(leaver, engine.Leave{StandIn: standIn})
		if _, ok := engine.SeatOf(h.g.State, leaver); ok {
			t.Fatalf("after leaving, the player still plays a seat")
		}
		h.play(rand.New(rand.NewPCG(uint64(moves), 3)), 12)
		h.must(leaver, engine.TakeSeatBack{})
		back, ok := engine.SeatOf(h.g.State, leaver)
		if !ok || back != seat {
			t.Fatalf("after returning the player holds seat %d (%t), want %d", back, ok, seat)
		}
		h.play(rand.New(rand.NewPCG(uint64(moves), 4)), 12)
	}
}

func TestHostLeavingAStartedGameRoundTrips(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, users := startedTable(t, tx, seedFrom(300), 3)
	h.play(rand.New(rand.NewPCG(8, 8)), 10)
	before := hostOf(t, h.g.State)
	if before != users[0] {
		t.Fatalf("the host is %d, want %d", before, users[0])
	}
	h.must(users[0], engine.Leave{StandIn: standIn})
	after := hostOf(t, h.g.State)
	if after == users[0] || after == 0 {
		t.Fatalf("after the host left, the host is %d", after)
	}
	if got := queryInt(t, tx, "SELECT host_id FROM games WHERE id = $1", h.g.ID); engine.PlayerID(got) != after {
		t.Fatalf("stored host %d, want %d", got, after)
	}
	// The new host's powers are theirs to use, and the old host may return.
	h.play(rand.New(rand.NewPCG(9, 9)), 10)
	h.must(users[0], engine.TakeSeatBack{})
}

func TestLastHumanLeavingAbandonsAndRoundTrips(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// 0: just started; 2: mid-bidding; 4: trump to choose; 5: first trick;
	// 8: mid-trick; 57 and 80: a round boundary and the next round.
	for _, moves := range []int{0, 2, 4, 5, 8, 57, 80} {
		h, users := startedGameAfter(t, tx, 400+moves, moves)
		h.must(users[0], engine.Leave{StandIn: standIn})
		if h.g.State.Phase() == engine.PhaseAbandoned {
			t.Fatalf("the game was abandoned with a human still seated")
		}
		h.must(users[1], engine.Leave{StandIn: standIn})
		if _, ok := h.g.State.(engine.Abandoned); !ok {
			t.Fatalf("after %d moves the game is %+v, want abandoned", moves, h.g.State)
		}
		if _, ok := engine.ToAct(h.g.State); ok {
			t.Fatalf("a move is due in an abandoned game")
		}
	}
}

func TestSoleHumanLeavingAbandons(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, users := startedTable(t, tx, seedFrom(500), 1)
	h.play(rand.New(rand.NewPCG(2, 2)), 20)
	h.must(users[0], engine.Leave{StandIn: standIn})
	loaded, err := storage.Load(t.Context(), tx, h.g.ID)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	if loaded.State.Phase() != engine.PhaseAbandoned {
		t.Fatalf("phase %d, want abandoned", loaded.State.Phase())
	}
}
