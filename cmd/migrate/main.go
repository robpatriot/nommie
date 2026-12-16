// Command migrate brings the database up to the newest schema, then gives
// the restricted role the backend connects as its password and its rights.
// It is an explicit step of a deploy, run before the backends start; the
// backends never migrate.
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

	"github.com/robpatriot/nommie/internal/config"
	"github.com/robpatriot/nommie/internal/storage/migrations"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadMigration()
	if err == nil {
		err = run(ctx, log, cfg)
	}
	if err != nil {
		log.Error("migrating", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, cfg config.Migration) (err error) {
	db, err := sql.Open("pgx", cfg.OwnerURL)
	if err != nil {
		return fmt.Errorf("opening the database: %w", err)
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
	if err := migrations.GrantRole(ctx, db, cfg.Role, cfg.RolePassword); err != nil {
		return err
	}
	log.Info("granted the restricted role its rights", "role", cfg.Role)
	return nil
}
