//go:build integration

package storagetest

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// The fixture is one finished game, played with storage.Save, whose rows are
// kept in a schema of their own: the game tables stay empty, so the tests that
// count every user or list every game see none of it.
const fixtureSchema = "fixture"

// fixtureTables are the tables of play copied into the fixture's schema, in
// the order their foreign keys need. The seats are not kept: every copy
// brings its own.
var fixtureTables = []string{"rounds", "bids", "tricks", "plays", "round_scores", "game_results"}

// fixtureSeed fixes the fixture's deal, so that every run's fixture is the
// same game.
func fixtureSeed() engine.Seed {
	var s engine.Seed
	for i := range s {
		s[i] = byte(i*13 + 5)
	}
	return s
}

// BuildFixture plays the fixture game in the database conn is connected to,
// which must be freshly migrated, and keeps its rows in the fixture's schema.
// Each move is the first the engine offers the seat to act, saved as a change
// of its own. The game must load back as the moves made it. Afterwards the
// game tables and the users are empty again, and their ids start from 1.
func BuildFixture(ctx context.Context, conn *pgx.Conn) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		at := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		g, err := startFixture(ctx, tx, at)
		if err != nil {
			return fmt.Errorf("setting up the fixture: %w", err)
		}
		// The version at which each round's bidding began, for copies that
		// stop there.
		versions := map[int]int64{}
		g, err = playFirstLegal(ctx, tx, g, at, Finished, func(g storage.Game) {
			if b, ok := g.State.(engine.Bidding); ok && len(b.Bids) == 0 {
				versions[b.Number] = g.Version
			}
		})
		if err != nil {
			return fmt.Errorf("playing the fixture: %w", err)
		}
		if err := requireLoadsAs(ctx, tx, g); err != nil {
			return fmt.Errorf("checking the fixture: %w", err)
		}
		if len(versions) != engine.Rounds {
			return fmt.Errorf("the fixture began the bidding of %d rounds, want %d", len(versions), engine.Rounds)
		}
		return keepFixture(ctx, tx, g.ID, versions)
	})
}

// startFixture stores a started game of one human and three AI players.
func startFixture(ctx context.Context, tx pgx.Tx, at time.Time) (storage.Game, error) {
	user, err := storage.CreateUser(ctx, tx, storage.NewUser{
		Subject:     "fixture",
		Email:       "fixture@example.test",
		DisplayName: "fixture",
	})
	if err != nil {
		return storage.Game{}, fmt.Errorf("creating the fixture's user: %w", err)
	}
	pregame, err := engine.NewPregame(fixtureSeed(), user.ID)
	if err != nil {
		return storage.Game{}, fmt.Errorf("making the fixture's pregame: %w", err)
	}
	g, err := storage.CreateGame(ctx, tx, "fixture", "", pregame)
	if err != nil {
		return storage.Game{}, fmt.Errorf("creating the fixture's game: %w", err)
	}
	ai := engine.AI{Personality: "fixture", Difficulty: "fixture", Version: engine.AIVersion{Major: 1}}
	start := engine.StartGame{}
	for seat := 1; seat < engine.Seats; seat++ {
		start.Versions[seat] = ai.Version
	}
	changes := []engine.TableAction{
		engine.AddAI{AI: named(ai, "HAL")}, engine.AddAI{AI: named(ai, "ENIAC")}, engine.AddAI{AI: named(ai, "Ada")},
		engine.SetReady{Ready: true},
		start,
	}
	for _, change := range changes {
		after, events, err := engine.ApplyTable(g.State, user.ID, change)
		if err != nil {
			return storage.Game{}, fmt.Errorf("starting the fixture: %T refused: %w", change, err)
		}
		if g, err = storage.Save(ctx, tx, g, after, events, at); err != nil {
			return storage.Game{}, fmt.Errorf("starting the fixture: %w", err)
		}
	}
	return g, nil
}

// keepFixture moves the game's rows into the fixture's schema and empties the
// game tables and the users.
func keepFixture(ctx context.Context, tx pgx.Tx, id storage.GameID, versions map[int]int64) error {
	schema := pgx.Identifier{fixtureSchema}.Sanitize()
	statements := []string{
		"CREATE SCHEMA " + schema,
		"CREATE TABLE " + schema + ".games AS SELECT * FROM games WHERE id = $1",
	}
	for _, table := range fixtureTables {
		statements = append(statements, fmt.Sprintf("CREATE TABLE %s.%s AS SELECT * FROM %s WHERE game_id = $1",
			schema, pgx.Identifier{table}.Sanitize(), pgx.Identifier{table}.Sanitize()))
	}
	for _, statement := range statements {
		var args []any
		if statement != statements[0] {
			args = []any{int64(id)}
		}
		if _, err := tx.Exec(ctx, statement, args...); err != nil {
			return fmt.Errorf("keeping the fixture: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, "CREATE TABLE "+schema+".round_versions (number smallint PRIMARY KEY, version bigint NOT NULL)"); err != nil {
		return fmt.Errorf("keeping the fixture's versions: %w", err)
	}
	for number, version := range versions {
		if _, err := tx.Exec(ctx, "INSERT INTO "+schema+".round_versions VALUES ($1, $2)", number, version); err != nil {
			return fmt.Errorf("keeping the fixture's versions: %w", err)
		}
	}

	for _, statement := range []string{
		// The tests connect as the restricted role, whose name the fixture
		// does not know; they only ever read the fixture.
		"GRANT USAGE ON SCHEMA " + schema + " TO PUBLIC",
		"GRANT SELECT ON ALL TABLES IN SCHEMA " + schema + " TO PUBLIC",
		// Every row of play goes with its game, and a user's settings with
		// the user.
		"DELETE FROM games",
		"DELETE FROM users",
		"ALTER TABLE games ALTER COLUMN id RESTART",
		"ALTER TABLE users ALTER COLUMN id RESTART",
	} {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("emptying the game tables: %w", err)
		}
	}
	return nil
}

// named returns the AI with the seat's name given.
func named(ai engine.AI, name string) engine.AI {
	ai.Name = name
	return ai
}
