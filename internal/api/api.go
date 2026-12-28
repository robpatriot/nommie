// Package api serves everything under /api/: the calls of the API, defined
// in proto/, and the sign-in endpoints. It is where a request's user is
// required, its rate is limited, and every error the server's own code
// raises is turned into a response.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/gamestream"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/lobbystream"
	"github.com/robpatriot/nommie/internal/openstreams"
	"github.com/robpatriot/nommie/internal/ratelimit"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/userstream"
)

// Prefix is the path everything in this package is served under.
const Prefix = "/api"

// maxRequestBytes is the largest message a call may send. Every request of
// the API is a few fields.
const maxRequestBytes = 64 << 10

// compressMinBytes is the smallest answer the server compresses. A game's
// answer is around a kilobyte, far below what one round trip carries, so
// compressing it would cost the server time and save the caller none.
const compressMinBytes = 10 << 10

// DefaultLimits are the limits the server runs with. Calls are generous: a
// person playing makes a call every few seconds, and everyone behind one
// address shares its count. Signing in is tight: a person does it once. An
// open tab holds two streams, and a person's limit leaves room for many tabs
// and a poor connection.
var DefaultLimits = Limits{
	Calls:  ratelimit.Limit{Burst: 300, Every: time.Second / 50},
	SignIn: ratelimit.Limit{Burst: 10, Every: 6 * time.Second},

	StreamsPerUser:    20,
	StreamsPerAddress: 100,
}

// Limits holds the limits of the API. Each server process counts for itself.
type Limits struct {
	// Calls limits the calls one network address makes to the API.
	Calls ratelimit.Limit
	// SignIn limits the requests one network address makes to the sign-in
	// endpoints.
	SignIn ratelimit.Limit
	// StreamsPerUser is the most streams one user may have open at once, and
	// StreamsPerAddress the most one network address may. Each is 1 or more.
	StreamsPerUser    int
	StreamsPerAddress int
}

// Games is what the API asks of the game service, which is one.
type Games interface {
	CreateGame(ctx context.Context, host engine.PlayerID, name string, locked bool) (gameservice.Created, error)
	Enter(ctx context.Context, id storage.GameID, player engine.PlayerID, code string) error
	ChangeTable(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, action engine.TableAction, at time.Time) (gameservice.Change, error)
	Move(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, action engine.Action, at time.Time) (gameservice.Change, error)
	Delete(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, at time.Time) (gameservice.Change, error)
	Rename(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, name string) (gameservice.Change, error)
	View(ctx context.Context, id storage.GameID, player engine.PlayerID) (gameservice.Viewed, error)
	Version(ctx context.Context, id storage.GameID) (int64, error)
	WaitingGames(ctx context.Context, player engine.PlayerID) ([]storage.GameID, error)
	FinishedGames(ctx context.Context, player engine.PlayerID, after *storage.FinishedAfter, limit int) ([]storage.FinishedGame, error)
	PlayedGames(ctx context.Context) ([]storage.PlayedGame, error)
}

// A Notifier carries the news that a game or an account changed to every
// server process. The news holds nothing of what changed, and may not
// arrive.
type Notifier interface {
	// GameChanged announces a change that has committed. waited names the
	// people the game was waiting on before the change or is waiting on
	// after it, and lobby says whether it may have altered the lobby's lists.
	GameChanged(ctx context.Context, id storage.GameID, waited []engine.PlayerID, lobby bool) error
	// WatchGame returns a channel that receives whenever the game may have
	// changed, and a function that ends the watch.
	WatchGame(id storage.GameID) (changed <-chan struct{}, stop func())
	// UserChanged announces a change to the user's account that has
	// committed. lobby says whether it may have altered the lobby's lists.
	UserChanged(ctx context.Context, id engine.PlayerID, lobby bool) error
	// WatchUser returns a channel that receives whenever the games waiting
	// on the user or the user's account may have changed, and a function
	// that ends the watch.
	WatchUser(id engine.PlayerID) (changed <-chan struct{}, stop func())
}

// AITurns has the moves of AI players made. They are made outside any call.
type AITurns interface {
	// Play has the AI moves due in the game made. It does not wait for them.
	Play(ctx context.Context, id storage.GameID)
}

// Config holds what the API is built from.
type Config struct {
	Log      *slog.Logger
	Auth     *auth.Service
	Games    Games
	Accounts *account.Service
	Admin    *admin.Service
	Notifier Notifier
	AITurns  AITurns
	// Lobby holds the streams of the lobby. Its Run must be running.
	Lobby *lobbystream.Hub
	// Streams lists the open streams of every kind. Its Run must be running.
	// Nil only where no stream is opened.
	Streams *openstreams.List
	// StreamReads are the permits that every read of a game or user stream
	// takes. Lobby must have been given the same ones. Nil only where no
	// stream is opened.
	StreamReads *liveness.Permits
	// Stopping is closed when the server begins to shut down. Every open
	// stream then ends, so that its page connects again at once and does
	// not wait to miss a heartbeat. Nil for a server that is never stopped.
	Stopping <-chan struct{}
	// Proxies says which proxies are believed about a caller's address.
	Proxies ratelimit.Proxies
	Limits  Limits
}

// NewHandler returns the handler of every path under Prefix.
func NewHandler(cfg Config) http.Handler {
	mux := http.NewServeMux()

	// Each limit comes before the look-up of the session, so that a refused
	// request costs no query.
	signIn := http.NewServeMux()
	cfg.Auth.Register(signIn)
	signInLimit := ratelimit.NewByAddress(cfg.Log, cfg.Limits.SignIn, cfg.Proxies)
	mux.Handle(Prefix+"/auth/", signInLimit.Middleware(cfg.Auth.Middleware(signIn)))

	options := connect.WithHandlerOptions(
		connect.WithInterceptors(NewInterceptor(cfg.Log, cfg.Streams, cfg.Limits.StreamsPerUser, cfg.Limits.StreamsPerAddress)),
		connect.WithReadMaxBytes(maxRequestBytes),
		connect.WithCompressMinBytes(compressMinBytes),
	)
	calls := http.NewServeMux()
	users := userService{
		accounts: cfg.Accounts,
		notifier: cfg.Notifier,
		streams:  userstream.New(cfg.Games, cfg.Accounts, cfg.Notifier, cfg.StreamReads, cfg.Stopping),
		log:      cfg.Log,
	}
	calls.Handle(nommiev1connect.NewUserServiceHandler(users, options))
	games := gameService{
		games:    cfg.Games,
		notifier: cfg.Notifier,
		aiTurns:  cfg.AITurns,
		streams:  gamestream.New(cfg.Games, cfg.Notifier, cfg.AITurns, cfg.StreamReads, cfg.Stopping),
		log:      cfg.Log,
	}
	calls.Handle(nommiev1connect.NewGameServiceHandler(games, options))
	calls.Handle(nommiev1connect.NewLobbyServiceHandler(lobbyService{hub: cfg.Lobby, games: cfg.Games}, options))
	calls.Handle(nommiev1connect.NewStatsServiceHandler(statsService{games: cfg.Games}, options))
	admins := adminService{admin: cfg.Admin, notifier: cfg.Notifier, log: cfg.Log}
	calls.Handle(nommiev1connect.NewAdminServiceHandler(admins, options))
	callLimit := ratelimit.NewByAddress(cfg.Log, cfg.Limits.Calls, cfg.Proxies)
	mux.Handle(Prefix+"/", http.StripPrefix(Prefix, LimitCalls(callLimit, cfg.Auth.Middleware, calls)))

	return mux
}
