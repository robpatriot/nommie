// Command server is the Nommie backend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/config"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/lobbystream"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/openstreams"
	"github.com/robpatriot/nommie/internal/storage/migrations"
	"github.com/robpatriot/nommie/internal/trace"
)

const (
	readHeaderTimeout = 10 * time.Second
	// readTimeout bounds the arrival of a whole request, headers and body.
	// The HTTP server lifts it once the body has been read, so it does not
	// end a stream.
	readTimeout     = 10 * time.Second
	shutdownTimeout = 10 * time.Second
	// startupTimeout bounds the checks of the database made before serving.
	startupTimeout = 10 * time.Second

	// maxConns is the size of the pool of connections to the database: the
	// same on every host, where pgx's default follows the number of CPUs.
	// Listening for announcements holds one connection more. All the
	// backends together, and the extra one a deploy starts before it stops
	// an old one, must fit in what Postgres accepts, 100 by default.
	// Chosen by measuring on four CPUs: more connections made calls no
	// faster.
	maxConns = 8
	// maxStreamReads is how many reads open streams may make at once, however
	// many streams one change wakes, and maxAIDatabase how many AI moves may
	// be read or stored at once, however many games are at an AI's turn.
	// Together they must be fewer than maxConns: the connections left over
	// are kept for calls, which may use the others too, and for the check of
	// open streams' sessions, which uses one at most.
	maxStreamReads = 4
	maxAIDatabase  = 2
	// maxAIChoosing is how many AI moves may be chosen at once. Choosing uses
	// no connection but keeps a processor busy, so without a limit many games
	// at an AI's turn would slow every call.
	maxAIChoosing = 2
)

// commit is the commit the server was built from. The image's build sets it
// with the linker, as <commit> or, for a build of uncommitted work,
// <commit>-dirty-<time>; a build that does not, such as go run, keeps this
// value.
var commit = "development"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Restore default signal handling once shutdown starts, so a second
	// signal ends the process at once.
	context.AfterFunc(ctx, stop)

	log := slog.New(trace.NewLogHandler(slog.NewJSONHandler(os.Stdout, nil)))
	cfg, err := config.Load()
	if err != nil {
		log.Error("reading the configuration", "error", err)
		os.Exit(1)
	}
	if err := run(ctx, log, cfg); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// run starts the server and serves until ctx is cancelled.
func run(ctx context.Context, log *slog.Logger, cfg config.Config) error {
	pool, err := openDatabase(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	authn, err := auth.New(pool, log, auth.Config{
		PublicURL:    cfg.PublicURL,
		IssuerURL:    cfg.IssuerURL,
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Allowlist:    cfg.Allowlist,
		AdminEmail:   cfg.AdminEmail,
	})
	if err != nil {
		return err
	}

	// The listener for announcements runs until this function returns, and
	// is waited for before the pool it draws on is closed.
	ctx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer background.Wait()
	defer cancel()
	notifier := notify.New(pool, log)
	background.Go(func() { notifier.Listen(ctx) })
	streams := openstreams.New(authn, notifier, log)
	background.Go(func() { streams.Run(ctx) })

	games := gameservice.New(pool, log, nil)
	aiTurns := aiturns.New(games, notifier, aiturns.Limits{Database: maxAIDatabase, Choosing: maxAIChoosing}, log)
	// A server that stopped between a change and the AI move that follows
	// it left the game waiting. Serving does not wait for this.
	background.Go(func() { aiTurns.Recover(ctx) })

	stopping := make(chan struct{})
	streamReads := liveness.NewPermits(maxStreamReads)
	lobby := lobbystream.New(games, notifier, streamReads, stopping, log)
	// The hub stops only once serve has ended every stream and returned, so
	// that an open lobby stream ends cleanly, as the others do, and not by
	// the hub's own end. Deferred last, it runs before the wait above.
	lobbyCtx, stopLobby := context.WithCancel(context.WithoutCancel(ctx))
	defer stopLobby()
	background.Go(func() { lobby.Run(lobbyCtx) })
	apiHandler := api.NewHandler(api.Config{
		Log:         log,
		Auth:        authn,
		Games:       games,
		Accounts:    account.New(pool),
		Admin:       admin.New(pool),
		Notifier:    notifier,
		AITurns:     aiTurns,
		Lobby:       lobby,
		Streams:     streams,
		StreamReads: streamReads,
		Stopping:    stopping,
		Proxies:     cfg.TrustedProxies,
		Limits:      serverLimits(cfg.SignInBurst),
	})

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", cfg.ListenAddr, err)
	}
	log.Info("starting", "commit", commit)
	return serve(ctx, log, ln, newHandler(log, pool, commit, apiHandler), func() { close(stopping) }, aiTurns.Stop)
}

// serverLimits returns the limits the server runs with: api.DefaultLimits,
// with the sign-in burst replaced when the setting gives one. A crowd signing
// in together from one address, or a test run that does, needs more than the
// default burst at once.
func serverLimits(signInBurst int) api.Limits {
	limits := api.DefaultLimits
	if signInBurst > 0 {
		limits.SignIn.Burst = signInBurst
	}
	return limits
}

// openDatabase returns a pool of connections to a database that is reachable
// and has every migration this program was built with. The server
// exits on either fault and is restarted; it never waits for a database or
// migrates one.
func openDatabase(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()

	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	cfg.MaxConns = maxConns
	// Creating a pool connects to nothing; the ping is the first use.
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("reaching the database: %w", err)
	}
	if err := migrations.CheckApplied(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("checking the schema: %w", err)
	}
	return pool, nil
}

// serve answers calls on ln until ctx is cancelled, then shuts down within
// shutdownTimeout. It closes ln.
//
// endStreams is called first when shutting down, and must make every open
// stream return. The HTTP server's own shutdown waits for each request to
// finish and ends none, so a stream left open would hold it until the
// timeout, and its page would learn nothing until it missed a heartbeat.
//
// finish is called last, once no call is in progress, and must wait for
// the work that calls started and left running: the AI moves in hand. It
// shares the one timeout.
func serve(ctx context.Context, log *slog.Logger, ln net.Listener, handler http.Handler, endStreams func(), finish func(context.Context) error) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: readTimeout}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	log.Info("listening", "addr", ln.Addr().String())

	select {
	case err := <-served:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}

	// The parent context is already cancelled; the deadline must outlive it.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	endStreams()
	shutdownErr := srv.Shutdown(shutdownCtx)
	finishErr := finish(shutdownCtx)
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}
	if err := errors.Join(shutdownErr, finishErr); err != nil {
		return fmt.Errorf("shutting down: %w", err)
	}
	return nil
}
