//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// envOver serves the API with games in place of the game service. People
// still sign in against a real database.
func envOver(t *testing.T, games api.Games) *gameEnv {
	t.Helper()
	acc := newAccounts(t, nil)
	logs := &sink{}
	srv := start(t, api.NewHandler(api.Config{
		Log:         slogTo(logs),
		Auth:        acc.svc,
		Accounts:    account.New(acc.pool),
		Games:       games,
		Notifier:    &announced{},
		AITurns:     noAITurns{},
		Streams:     uncheckedStreams(),
		StreamReads: liveness.NewPermits(6),
		Limits:      api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	}))
	base := srv.URL + api.Prefix
	return &gameEnv{
		t:      t,
		acc:    acc,
		base:   base,
		client: nommiev1connect.NewGameServiceClient(srv.Client(), base, compatible()),
		logs:   logs,
	}
}

// failingGames is a game service whose every read fails.
type failingGames struct {
	api.Games
	err error
}

func (f failingGames) View(context.Context, storage.GameID, engine.PlayerID) (gameservice.Viewed, error) {
	return gameservice.Viewed{}, f.err
}

func (f failingGames) Version(context.Context, storage.GameID) (int64, error) {
	return 0, f.err
}

// requireStreamLogged requires one line about WatchGame, with the code, at
// the level.
func requireStreamLogged(t *testing.T, g *gameEnv, code string, level slog.Level) {
	t.Helper()
	lines := g.logs.about(nommiev1connect.GameServiceWatchGameProcedure)
	if len(lines) != 1 {
		t.Fatalf("%d lines logged about the stream, want 1: %v", len(lines), lines)
	}
	if got := lines[0].attrs["code"]; !strings.Contains(got, code) || lines[0].level != level {
		t.Errorf("logged code %q at %v, want %s at %v", got, lines[0].level, code, level)
	}
}

// A stream whose read of the game ran out of its time ends as a timeout,
// with a warning and not an error in the logs.
func TestAStreamWhoseReadRanOutOfTimeIsATimeout(t *testing.T) {
	t.Parallel()
	g := envOver(t, failingGames{err: fmt.Errorf("viewing game 7: %w: %w", liveness.ErrReadTimeout, context.DeadlineExceeded)})
	hana := g.person("Hana")
	g.watch(hana, 7, 0).failed(failure{connect.CodeDeadlineExceeded, nommiev1.ErrorCode_ERROR_CODE_TIMEOUT, nil})
	requireStreamLogged(t, g, "TIMEOUT", slog.LevelWarn)
}

// A stream that could not reach the database ends as unavailable.
func TestAStreamThatCannotReachTheDatabaseIsUnavailable(t *testing.T) {
	t.Parallel()
	// A pool whose database refuses every connection: the address is of a
	// listener that has closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := "postgres://nobody@" + ln.Addr().String() + "/nothing"
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), gone)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	g := envOver(t, gameservice.New(pool, discard(), nil))
	hana := g.person("Hana")
	g.watch(hana, 7, 0).failed(wantUnavailable)
	requireStreamLogged(t, g, "SERVICE_UNAVAILABLE", slog.LevelWarn)
}

// envelope frames a message as the Connect protocol sends one on a stream.
func envelope(message []byte) []byte {
	framed := make([]byte, 5, 5+len(message))
	binary.BigEndian.PutUint32(framed[1:], uint32(len(message)))
	return append(framed, message...)
}

// The transport's own refusals of a stream's request pass through the
// interceptor, which sends them on as they are: the transport's code, no
// detail of this server's, and no fault in the logs.
func TestTheTransportsRefusalOfAStreamsRequestIsSentUnchanged(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	hana := g.person("Hana")
	tests := []struct {
		name    string
		message []byte
		code    string
	}{
		{"a message that cannot be decoded", []byte(`{`), "invalid_argument"},
		{"a message over the size limit", bytes.Repeat([]byte(" "), 70<<10), "resource_exhausted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, out := post(t, g.base+nommiev1connect.GameServiceWatchGameProcedure, "application/connect+json",
				envelope(tt.message), http.Header{"Cookie": {sessionCookie + "=" + hana.token}})
			if !bytes.Contains(out, []byte(`"`+tt.code+`"`)) {
				t.Errorf("answered %q, want the code %s", out, tt.code)
			}
			if bytes.Contains(out, []byte("details")) || bytes.Contains(out, []byte("ERROR_CODE")) {
				t.Errorf("the answer %q holds a detail of this server's", out)
			}
		})
	}
	for _, line := range g.logs.about(nommiev1connect.GameServiceWatchGameProcedure) {
		if line.level > slog.LevelInfo {
			t.Errorf("logged at %v: %s", line.level, line.text())
		}
	}
	if n := len(g.logs.about(nommiev1connect.GameServiceWatchGameProcedure)); n != len(tests) {
		t.Errorf("%d lines logged about the stream, want one for each refusal", n)
	}
}
