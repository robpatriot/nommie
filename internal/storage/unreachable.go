package storage

import (
	"context"
	"errors"
	"io"
	"syscall"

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
// those failures and name no error of the driver's. Add one only with a test
// that produces it.
//
// One of them, io.ErrUnexpectedEOF, is also what many decoders return for
// data that ended early. Damaged stored data is a fault, so code that decodes
// it must not let that error through: it would be taken for a lost connection.
// The same holds for the errors of any other connection, such as a caller's:
// nothing in them tells it from the database's.
func Unreachable(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) {
		return true
	}
	// The statement that meets the loss gets the error of the socket: the
	// other end closed the connection, or reset it. The driver then closes
	// its own end, and says only that of it afterwards.
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, pgconn.ErrConnClosed) {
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
