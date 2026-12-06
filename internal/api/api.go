// Package api serves everything under /api/: the calls of the API, defined
// in proto/, and the sign-in endpoints. It is where a request's user is
// required, its rate is limited, and every error the server's own code
// raises is turned into a response.
package api

import (
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// Prefix is the path everything in this package is served under.
const Prefix = "/api"

// maxRequestBytes is the largest message a call may send. Every request of
// the API is a few fields.
const maxRequestBytes = 64 << 10

// DefaultLimits are the limits the server runs with. Calls are generous: a
// person playing makes a call every few seconds, and everyone behind one
// address shares its count. Signing in is tight: a person does it once.
var DefaultLimits = Limits{
	Calls:  ratelimit.Limit{Burst: 300, Every: time.Second / 50},
	SignIn: ratelimit.Limit{Burst: 10, Every: 6 * time.Second},
}

// Limits holds the rate limits of the API. Each counts the requests of one
// network address.
type Limits struct {
	// Calls limits the calls of the API.
	Calls ratelimit.Limit
	// SignIn limits the requests one network address makes to the sign-in
	// endpoints.
	SignIn ratelimit.Limit
}

// Config holds what the API is built from.
type Config struct {
	Log   *slog.Logger
	Auth  *auth.Service
	Games *gameservice.Service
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
		connect.WithInterceptors(NewInterceptor(cfg.Log)),
		connect.WithReadMaxBytes(maxRequestBytes),
	)
	calls := http.NewServeMux()
	calls.Handle(nommiev1connect.NewUserServiceHandler(userService{}, options))
	calls.Handle(nommiev1connect.NewGameServiceHandler(gameService{games: cfg.Games}, options))
	callLimit := ratelimit.NewByAddress(cfg.Log, cfg.Limits.Calls, cfg.Proxies)
	mux.Handle(Prefix+"/", http.StripPrefix(Prefix, LimitCalls(callLimit, cfg.Auth.Middleware, calls)))

	return mux
}
