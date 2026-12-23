// Command migrate brings the database up to the newest schema, records which
// versions that schema serves, then gives the restricted role the backend
// connects as its password and its rights.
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

// The record of this build, set with the linker when an image is built
// (deploy/Dockerfile.backend): its image's tag, its commit's time, the versions its schema
// serves as scripts/schema-record prints them, and yes or no, whether they
// were found from the tags the checkout held. All are empty in a program
// built any other way, such as by go run in development, whose database no
// deploy asks about.
var commit, commitTime, servesFrom, tagsAsHeld string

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
	if err := record(ctx, log, db); err != nil {
		return err
	}
	if err := migrations.GrantRole(ctx, db, cfg.Role, cfg.RolePassword); err != nil {
		return err
	}
	log.Info("granted the restricted role its rights", "role", cfg.Role)
	return nil
}

// record stores this build's record of the versions its schema serves. It
// comes after the migrations and fails the step when it cannot be written,
// so that no backend is replaced on a schema the record does not describe.
func record(ctx context.Context, log *slog.Logger, db *sql.DB) error {
	if commit == "" && commitTime == "" && servesFrom == "" && tagsAsHeld == "" {
		log.Info("this build carries no record of the versions its schema serves")
		return nil
	}
	r, err := migrations.ParseRecord(commit, commitTime, servesFrom, tagsAsHeld)
	if err != nil {
		return err
	}
	written, err := migrations.WriteRecord(ctx, db, r)
	if err != nil {
		return err
	}
	if written {
		log.Info("recorded the versions the schema serves", "tag", r.Tag, "from", r.BoundaryName, "reason", r.Reason)
	} else {
		log.Info("the schema record is of a build as new or newer, and stays")
	}
	return nil
}
