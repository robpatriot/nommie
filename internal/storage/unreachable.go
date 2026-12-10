package storage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// Unreachable reports whether err means the database could not be reached:
// no connection could be made, or the one in use was lost. Such a fault may
// pass by itself, so the caller should be told to try again.
//
// An error the database returned for a statement it ran is not one. That is
// a fault in the program, and trying again will not cure it.
//
// A context that ended is not one either, even where it ended an attempt to
// connect: the caller decides what its own limits mean. For that reason the
// test is never net.Error: context.DeadlineExceeded is one, so every time
// limit would count as an outage.
//
// The cases below are what the driver was seen to return for real failures,
// which differed from what its source suggested; the integration tests cause
// those failures and name no error. No error of the network or of data that
// ended early is listed: none was seen, and io.ErrUnexpectedEOF is also what
// a decoder returns for damaged stored data, which is a fault. Add one only
// with a test that produces it.
func Unreachable(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) {
		return true
	}
	// The driver closes a connection whose socket failed, and says only
	// this of it, then and afterwards.
	if errors.Is(err, pgconn.ErrConnClosed) {
		return true
	}
	// The server ends the connection with every error of these severities:
	// it is shutting down, it was told to end the session, it crashed.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.SeverityUnlocalized == "FATAL" || pgErr.SeverityUnlocalized == "PANIC"
	}
	return false
}
