package storage_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robpatriot/nommie/internal/storage"
)

func TestUnreachable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"no error", nil, false},
		{"the connection was closed", pgconn.ErrConnClosed, true},
		{"the connection ended with an answer owed", io.ErrUnexpectedEOF, true},
		{"an early end as the time limit ran out", errors.Join(io.ErrUnexpectedEOF, context.DeadlineExceeded), false},
		{"a connection lost as the time limit ran out", errors.Join(pgconn.ErrConnClosed, context.DeadlineExceeded), false},
		{"the server ended the session", &pgconn.PgError{SeverityUnlocalized: "FATAL", Code: "57P01"}, true},
		{"the server crashed", &pgconn.PgError{SeverityUnlocalized: "PANIC", Code: "XX000"}, true},
		{"a statement broke a constraint", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "23505"}, false},
		{"no row", pgx.ErrNoRows, false},
		{"a time limit ran out", context.DeadlineExceeded, false},
		{"the caller went away", context.Canceled, false},
		{"an error of the program's own", errors.New("rows that do not fit together"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := storage.Unreachable(c.err); got != c.want {
				t.Errorf("Unreachable = %v, want %v", got, c.want)
			}
			if c.err == nil {
				return
			}
			wrapped := fmt.Errorf("moving in game 7: %w", fmt.Errorf("loading: %w", c.err))
			if got := storage.Unreachable(wrapped); got != c.want {
				t.Errorf("Unreachable of the wrapped error = %v, want %v", got, c.want)
			}
		})
	}
}
