// Command migrate brings the database named by DATABASE_URL up to the newest
// schema. It is an explicit step of a deploy, run before the backends start
// (D-47); the backends never migrate.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	// Registers the "pgx" driver with database/sql, which the migration
	// library works through.
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/robpatriot/nommie/internal/storage/migrations"
)

const databaseURLVar = "DATABASE_URL"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(ctx, log, os.Getenv(databaseURLVar)); err != nil {
		log.Error("migrating", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, databaseURL string) (err error) {
	if databaseURL == "" {
		return fmt.Errorf("%s is not set", databaseURLVar)
	}
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("reading %s: %w", databaseURLVar, err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	applied, err := migrations.Apply(ctx, db)
	if err != nil {
		return err
	}
	for _, name := range applied {
		log.Info("applied", "migration", name)
	}
	if len(applied) == 0 {
		log.Info("the schema is already current")
	}
	return nil
}
