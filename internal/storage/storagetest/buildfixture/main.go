//go:build integration

// Command buildfixture plays the fixture game into a freshly migrated test
// database: scripts/test runs it on each run's template. It takes the
// database's URL as its one argument.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: buildfixture DATABASE_URL")
		os.Exit(2)
	}
	if err := run(ctx, os.Args[1]); err != nil {
		fmt.Fprintf(os.Stderr, "building the fixture game: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, databaseURL string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connecting to the template: %w", err)
	}
	err = storagetest.BuildFixture(ctx, conn)
	if closeErr := conn.Close(context.Background()); err == nil {
		err = closeErr
	}
	return err
}
