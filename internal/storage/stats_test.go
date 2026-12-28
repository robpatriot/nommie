//go:build integration

package storage_test

import (
	crand "crypto/rand"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

func playedGames(t tb, tx pgx.Tx) []storage.PlayedGame {
	games, err := storage.PlayedGames(t.Context(), tx)
	if err != nil {
		t.Fatalf("reading the played games: %v", err)
	}
	return games
}

func playedIDs(games []storage.PlayedGame) []storage.GameID {
	ids := make([]storage.GameID, len(games))
	for i, g := range games {
		ids[i] = g.ID
	}
	return ids
}

// finishedCopy stores a finished copy of the fixture with the seats, ended at
// the instant.
func finishedCopy(t *testing.T, tx pgx.Tx, host engine.PlayerID, seats [engine.Seats]engine.Occupant, ended time.Time) storage.Game {
	t.Helper()
	return storagetest.CopyFinished(t, tx, storagetest.Copy{
		Name: "test game", Host: host, Seats: seats, Created: ended, Started: ended, Ended: ended,
	})
}

func namedUser(t *testing.T, tx pgx.Tx, name string) engine.PlayerID {
	t.Helper()
	subject := crand.Text()
	user, err := storage.CreateUser(t.Context(), tx, storage.NewUser{
		Subject: subject, Email: subject + "@example.test", DisplayName: name,
	})
	if err != nil {
		t.Fatalf("creating %s: %v", name, err)
	}
	return user.ID
}

func exec(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	tag, err := tx.Exec(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if tag.RowsAffected() == 0 {
		t.Fatalf("%s: no row changed", sql)
	}
}

const (
	markBid   = "UPDATE bids SET stand_in = true WHERE game_id = $1 AND round = $2 AND seat = $3"
	markCard  = "UPDATE plays SET stand_in = true WHERE game_id = $1 AND round = $2 AND seat = $3 AND trick = $4"
	markTrump = "UPDATE rounds SET trump_stand_in = true WHERE game_id = $1 AND number = $2"
)

// Only finished games are read, and stand-ins' moves in a game not finished
// are of no account.
func TestPlayedGamesAreTheFinishedOnes(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)

	if got := playedGames(t, tx); len(got) != 0 {
		t.Fatalf("with no game, %v", playedIDs(got))
	}
	newTable(t, tx, seedFrom(901))
	startedGameAfter(t, tx, 902, 40)
	inProgress, _ := copied(t, tx, 5, day(2022, 4, 1))
	exec(t, tx, "UPDATE bids SET stand_in = true WHERE game_id = $1", inProgress.ID)
	exec(t, tx, "UPDATE plays SET stand_in = true WHERE game_id = $1", inProgress.ID)
	exec(t, tx, "UPDATE rounds SET trump_stand_in = true WHERE game_id = $1 AND trump_seat IS NOT NULL", inProgress.ID)
	if got := playedGames(t, tx); len(got) != 0 {
		t.Fatalf("with no finished game, %v", playedIDs(got))
	}

	finished, _ := copied(t, tx, 0, day(2022, 4, 2))
	got := playedGames(t, tx)
	if !slices.Equal(playedIDs(got), []storage.GameID{finished.ID}) {
		t.Fatalf("read %v, want only game %d", playedIDs(got), finished.ID)
	}
}

// The games come in the order they ended, then by id.
func TestPlayedGamesComeInTheOrderTheyEnded(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	seats := [engine.Seats]engine.Occupant{engine.Human{Player: u, Joined: 1}, cautious, cautious, cautious}
	late := finishedCopy(t, tx, u, seats, day(2022, 3, 3))
	early := finishedCopy(t, tx, u, seats, day(2022, 3, 1))
	alsoLate := finishedCopy(t, tx, u, seats, day(2022, 3, 3))
	middle := finishedCopy(t, tx, u, seats, day(2022, 3, 2))

	got := playedGames(t, tx)
	want := []storage.GameID{early.ID, middle.ID, late.ID, alsoLate.ID}
	if !slices.Equal(playedIDs(got), want) {
		t.Fatalf("read %v, want %v", playedIDs(got), want)
	}
	for i, ended := range []time.Time{day(2022, 3, 1), day(2022, 3, 2), day(2022, 3, 3), day(2022, 3, 3)} {
		if !got[i].Ended.Equal(ended) {
			t.Errorf("game %d ended %v, want %v", got[i].ID, got[i].Ended, ended)
		}
	}
}

// Each game has the seats as they were at the end, the display names of the
// people in them, and every round as the loaded game has it.
func TestPlayedGamesAgreeWithTheLoadedGame(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	hana, gus := namedUser(t, tx, "Hana"), namedUser(t, tx, "Gus")
	left := standIn
	left.Original = engine.Human{Player: gus, Joined: 2}
	mixed := finishedCopy(t, tx, hana, [engine.Seats]engine.Occupant{
		engine.Human{Player: hana, Joined: 1}, cautious, left, reckless,
	}, day(2022, 5, 1))
	ivy := namedUser(t, tx, "Ivy")
	other := finishedCopy(t, tx, ivy, [engine.Seats]engine.Occupant{
		cautious, cautious, cautious, engine.Human{Player: ivy, Joined: 1},
	}, day(2022, 5, 2))

	got := playedGames(t, tx)
	if len(got) != 2 {
		t.Fatalf("read %v, want two games", playedIDs(got))
	}
	for i, want := range []struct {
		game  storage.Game
		names map[engine.PlayerID]string
	}{
		{mixed, map[engine.PlayerID]string{hana: "Hana", gus: "Gus"}},
		{other, map[engine.PlayerID]string{ivy: "Ivy"}},
	} {
		played := got[i]
		fin, ok := want.game.State.(engine.Finished)
		if !ok {
			t.Fatalf("the copy is a %T", want.game.State)
		}
		if played.ID != want.game.ID {
			t.Fatalf("game %d is %d, want %d", i, played.ID, want.game.ID)
		}
		if !reflect.DeepEqual(played.Seats, fin.Seats) {
			t.Errorf("game %d seats %+v, want %+v", played.ID, played.Seats, fin.Seats)
		}
		for p, name := range want.names {
			if played.Names[p] != name {
				t.Errorf("game %d names %d %q, want %q", played.ID, p, played.Names[p], name)
			}
		}
		rounds := engine.CompletedRounds(fin.Completed)
		if len(rounds) != engine.Rounds || len(played.Rounds) != engine.Rounds {
			t.Fatalf("game %d has %d rounds, the loaded game %d, want 26", played.ID, len(played.Rounds), len(rounds))
		}
		for n, round := range played.Rounds {
			if round.RoundResult != rounds[n].RoundResult || round.TrumpSeat != rounds[n].TrumpChooser {
				t.Errorf("game %d round %d: %+v chosen by %d, want %+v chosen by %d",
					played.ID, n+1, round.RoundResult, round.TrumpSeat, rounds[n].RoundResult, rounds[n].TrumpChooser)
			}
			if round.StoodIn != [engine.Seats]bool{} {
				t.Errorf("game %d round %d: stood in %v, though no move is marked", played.ID, n+1, round.StoodIn)
			}
		}
	}
}

// A stand-in's bid, choice of trump or card each marks that seat and round,
// and no other.
func TestPlayedGamesMarkTheStandInsMoves(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	seats := [engine.Seats]engine.Occupant{engine.Human{Player: u, Joined: 1}, cautious, cautious, cautious}

	type mark struct {
		round int // from 1
		seat  engine.Seat
	}
	type marked struct {
		id   storage.GameID
		want []mark
	}
	var cases []marked
	add := func(change func(storage.GameID, []engine.CompletedRound) []mark) {
		g := finishedCopy(t, tx, u, seats, day(2022, 6, 1+len(cases)))
		rounds := engine.CompletedRounds(g.State.(engine.Finished).Completed)
		cases = append(cases, marked{id: g.ID, want: change(g.ID, rounds)})
	}
	// A bid.
	add(func(id storage.GameID, _ []engine.CompletedRound) []mark {
		exec(t, tx, markBid, id, 3, 2)
		return []mark{{3, 2}}
	})
	// A choice of trump: the seat that chose it.
	add(func(id storage.GameID, rounds []engine.CompletedRound) []mark {
		exec(t, tx, markTrump, id, 7)
		return []mark{{7, rounds[6].TrumpChooser}}
	})
	// A card, the last of its hand, in the last round.
	add(func(id storage.GameID, rounds []engine.CompletedRound) []mark {
		exec(t, tx, markCard, id, 26, 1, rounds[25].HandSize)
		return []mark{{26, 1}}
	})
	// Every card of a seat's round marks it once, as do all three kinds
	// together.
	add(func(id storage.GameID, rounds []engine.CompletedRound) []mark {
		exec(t, tx, "UPDATE plays SET stand_in = true WHERE game_id = $1 AND round = 1 AND seat = 0", id)
		exec(t, tx, markBid, id, 1, 0)
		exec(t, tx, markBid, id, 12, 3)
		exec(t, tx, markCard, id, 12, 3, 2)
		exec(t, tx, markTrump, id, 12)
		return []mark{{1, 0}, {12, 3}, {12, rounds[11].TrumpChooser}}
	})
	// A game with no mark among games with them.
	add(func(storage.GameID, []engine.CompletedRound) []mark { return nil })

	got := playedGames(t, tx)
	if len(got) != len(cases) {
		t.Fatalf("read %v, want %d games", playedIDs(got), len(cases))
	}
	for i, c := range cases {
		if got[i].ID != c.id {
			t.Fatalf("game %d is %d, want %d", i, got[i].ID, c.id)
		}
		var want [engine.Rounds][engine.Seats]bool
		for _, m := range c.want {
			want[m.round-1][m.seat] = true
		}
		for n, round := range got[i].Rounds {
			if round.StoodIn != want[n] {
				t.Errorf("case %d round %d: stood in %v, want %v", i, n+1, round.StoodIn, want[n])
			}
		}
	}
}
