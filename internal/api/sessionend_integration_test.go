//go:build integration

package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/openstreams"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

const endedWithSession = "stream ended with its session"

var procedures = map[string]string{
	"WatchGame":  nommiev1connect.GameServiceWatchGameProcedure,
	"WatchUser":  nommiev1connect.UserServiceWatchUserProcedure,
	"WatchLobby": nommiev1connect.LobbyServiceWatchLobbyProcedure,
}

// endsSoon reads the stream to its end. The limit is far under the five
// minutes between timed checks, so that a stream only those would end fails
// here; a stream that ends never waits for it.
func (h *heldStream) endsSoon() error {
	h.t.Helper()
	limit := time.After(30 * time.Second)
	for {
		select {
		case _, ok := <-h.msgs:
			if !ok {
				return h.err
			}
		case <-limit:
			h.t.Fatal("the stream did not end with its session")
		}
	}
}

func (h *heldStream) endsCleanly() {
	h.t.Helper()
	if err := h.endsSoon(); err != nil {
		h.t.Errorf("the stream ended with %v, want no error", err)
	}
}

// again signs the same person in once more, as another browser would. n is the
// number person was given.
func (e *streamEnv) again(p *gamer, n int) *gamer {
	e.t.Helper()
	c := *p
	c.token, _ = e.acc.signIn(fmt.Sprintf("sub-%d", n), fmt.Sprintf("person%d@example.test", n), p.name)
	return &c
}

// post calls a sign-in endpoint of the server at base with the session token,
// requires a 204 and returns the session cookie it set, or "".
func authPost(t *testing.T, base, path, token string) string {
	t.Helper()
	url := strings.TrimSuffix(base, api.Prefix) + path
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = cookie(token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("POST %s answered %d, want 204", path, res.StatusCode)
	}
	for _, c := range res.Cookies() {
		if c.Name == sessionCookie {
			return c.Value
		}
	}
	return ""
}

// A survivor is a stream that must go on; shows makes it send something.
type survivor struct {
	name   string
	stream *heldStream
}

// changeEverything makes a change that every stream of the game, of the lobby
// and of each of the people is told of, and requires each survivor to be.
func (e *streamEnv) changeEverything(game int64, survivors []survivor, people []*gamer, rename string) {
	e.t.Helper()
	users := nommiev1connect.NewUserServiceClient(http.DefaultClient, e.base, compatible())
	joiner := e.person("Joiner" + rename)
	gok(joiner, e.client.JoinGame, &nommiev1.JoinGameRequest{GameId: game, Version: joiner.current(game)})
	for _, p := range people {
		gok(p, users.SetDisplayName, &nommiev1.SetDisplayNameRequest{DisplayName: p.name + rename})
	}
	for _, s := range survivors {
		s.stream.until(func(m any) bool {
			switch m := m.(type) {
			case *nommiev1.WatchGameResponse:
				return m.GetSnapshot() != nil
			case *nommiev1.WatchUserResponse:
				return m.GetAccount() != nil
			case *nommiev1.WatchLobbyResponse:
				return m.GetLists() != nil
			}
			return false
		})
	}
}

// drain takes what a stream has already been sent, so that what comes next is
// news.
func drain(s *heldStream) {
	for {
		select {
		case _, ok := <-s.msgs:
			if !ok {
				s.t.Fatalf("a stream that should go on has ended (%v)", s.err)
			}
		default:
			return
		}
	}
}

// ---- signing out, and signing in again ----

func TestEndingASessionEndsItsStreamsOnEveryProcessAndNoOthers(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		// end ends the session of the token.
		end func(t *testing.T, e *streamEnv, here, there, token string)
	}{
		"signing out on the process that holds the stream": {
			func(t *testing.T, _ *streamEnv, here, _, token string) { authPost(t, here, auth.SignOutPath, token) },
		},
		"signing out on another process": {
			func(t *testing.T, _ *streamEnv, _, there, token string) { authPost(t, there, auth.SignOutPath, token) },
		},
		"a sign-in that replaces the session": {
			func(t *testing.T, e *streamEnv, _, _, token string) {
				_, _, err := e.acc.svc.SignIn(t.Context(), auth.Identity{
					Subject: "sub-1", Email: "person1@example.test", EmailVerified: true,
				}, time.Now(), token)
				if err != nil {
					t.Fatal(err)
				}
			},
		},
		"a sign-in as someone else that replaces the session": {
			func(t *testing.T, e *streamEnv, _, _, token string) {
				_, _, err := e.acc.svc.SignIn(t.Context(), auth.Identity{
					Subject: "sub-new", Email: "new@example.test", EmailVerified: true,
				}, time.Now(), token)
				if err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newStreamEnv(t)
			_, there := e.serve(discard())
			ann := e.person("Ann") // sub-1
			bo := e.person("Bo")
			other := e.again(ann, 1)
			game, _ := ann.create("table")

			var ending []*heldStream
			var survivors []survivor
			// The streams of the session that ends, on both processes.
			for _, base := range []string{e.base, there} {
				for _, k := range streamKinds {
					ending = append(ending, k.open(t, base, game, cookie(ann.token)).admitted())
					survivors = append(survivors,
						survivor{k.name + " of the same person", k.open(t, base, game, cookie(other.token)).admitted()},
						survivor{k.name + " of someone else", k.open(t, base, game, cookie(bo.token)).admitted()})
				}
			}

			c.end(t, e, e.base, there, ann.token)

			for _, s := range ending {
				s.endsCleanly()
			}
			for _, k := range streamKinds {
				k.open(t, e.base, game, cookie(ann.token)).refusedAs(wantUnauthenticated)
				k.open(t, there, game, cookie(ann.token)).refusedAs(wantUnauthenticated)
			}
			for _, s := range survivors {
				drain(s.stream)
			}
			e.changeEverything(game, survivors, []*gamer{other, bo}, "x")
		})
	}
}

// ---- signing out everywhere else ----

func TestSigningOutElsewhereEndsTheStreamsOfTheOtherSessionsOnly(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	_, there := e.serve(discard())
	ann := e.person("Ann") // sub-1
	bo := e.person("Bo")
	phone := e.again(ann, 1)
	game, _ := ann.create("table")

	var ending []*heldStream
	var survivors []survivor
	for _, base := range []string{e.base, there} {
		for _, k := range streamKinds {
			ending = append(ending,
				k.open(t, base, game, cookie(ann.token)).admitted(),
				k.open(t, base, game, cookie(phone.token)).admitted())
			survivors = append(survivors, survivor{k.name + " of someone else", k.open(t, base, game, cookie(bo.token)).admitted()})
		}
	}

	renewed := *ann
	renewed.token = authPost(t, e.base, auth.RenewSessionPath, ann.token)
	if renewed.token == "" {
		t.Fatal("renew-session set no cookie")
	}
	for _, base := range []string{e.base, there} {
		for _, k := range streamKinds {
			s := k.open(t, base, game, cookie(renewed.token)).admitted()
			survivors = append(survivors, survivor{k.name + " of the kept session", s})
		}
	}
	authPost(t, there, auth.SignOutElsewherePath, renewed.token)

	for _, s := range ending {
		s.endsCleanly()
	}
	for _, k := range streamKinds {
		k.open(t, e.base, game, cookie(ann.token)).refusedAs(wantUnauthenticated)
		k.open(t, there, game, cookie(phone.token)).refusedAs(wantUnauthenticated)
		k.open(t, there, game, cookie(renewed.token)).admitted()
	}
	for _, s := range survivors {
		drain(s.stream)
	}
	e.changeEverything(game, survivors, []*gamer{&renewed, bo}, "x")
}

// ---- the places under the limits ----

func TestAStreamEndedWithItsSessionFreesItsPlaces(t *testing.T) {
	t.Parallel()
	for _, k := range streamKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			e := newProxiedEnv(t, streamLimits(1, 1))
			ann := e.person("Ann") // sub-1
			game, _ := ann.create("table")

			// Each needs the place of the one before, of the user's and of the
			// address's.
			for range 3 {
				next := e.again(ann, 1)
				s := k.open(t, e.base, game, as(ann, addressX)).admitted()
				k.open(t, e.base, game, as(next, addressX)).refusedAs(wantTooManyStreams)
				authPost(t, e.base, auth.SignOutPath, ann.token)
				s.endsCleanly()
				ann = next
			}
			k.open(t, e.base, game, as(ann, addressX)).admitted()
		})
	}
}

// ---- what is logged ----

func TestAStreamEndedWithItsSessionIsLoggedOnceAndNotAsFailed(t *testing.T) {
	t.Parallel()
	for _, k := range streamKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			e := newStreamEnv(t)
			ann := e.person("Ann")
			game, _ := ann.create("table")
			s := k.open(t, e.base, game, cookie(ann.token)).admitted()
			authPost(t, e.base, auth.SignOutPath, ann.token)
			s.endsCleanly()

			// The end of the response follows the last line of the call.
			lines := e.logs.about(procedures[k.name])
			if len(lines) != 1 {
				t.Fatalf("%d lines say how the stream ended, want 1: %v", len(lines), lines)
			}
			if lines[0].msg != endedWithSession || lines[0].level != slog.LevelInfo {
				t.Errorf("logged %q at %v, want %q at info", lines[0].msg, lines[0].level, endedWithSession)
			}
			hash := sha256.Sum256([]byte(ann.token))
			secrets := []string{
				ann.token, hex.EncodeToString(hash[:]), fmt.Sprint(hash),
				base64.RawStdEncoding.EncodeToString(hash[:]), base64.RawURLEncoding.EncodeToString(hash[:]),
				string(hash[:]),
			}
			for _, l := range e.logs.all() {
				for _, secret := range secrets {
					if strings.Contains(l.text(), secret) {
						t.Errorf("a line holds the token or its hash: %q", l.msg)
					}
				}
			}
		})
	}
}

// ---- an end between authentication and listing ----

// deafEnds announces nothing, as if every announcement were lost.
type deafEnds struct{}

func (deafEnds) WatchSessions() (<-chan struct{}, func() ([]engine.PlayerID, bool), func()) {
	return nil, func() ([]engine.PlayerID, bool) { return nil, false }, func() {}
}

func TestASessionThatEndsBeforeItsStreamIsListedStillEndsIt(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")

	streams := openstreams.New(a.svc, deafEnds{}, discard())
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		streams.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	impl := streamFunc(func(ctx context.Context, _ *connect.Request[nommiev1.GetMeRequest], _ *connect.ServerStream[nommiev1.GetMeResponse]) error {
		<-ctx.Done()
		return ctx.Err()
	})
	// Between the look-up of the session and the interceptor, the session is
	// signed out.
	signOutAfterAuthentication := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := auth.UserFrom(r.Context()); err != nil {
				t.Errorf("the request was not authenticated: %v", err)
			}
			if err := a.svc.SignOut(r.Context(), token); err != nil {
				t.Errorf("SignOut: %v", err)
			}
			next.ServeHTTP(w, r)
		})
	}
	front := a.front()
	logs := &sink{}
	srv := serveStream(t, impl, api.NewInterceptor(slogTo(logs), streams, 1, 1), func(h http.Handler) http.Handler {
		return front(signOutAfterAuthentication(h))
	})

	// callStream gives up after 30 seconds, far under a timed check.
	if _, err := callStream(t, srv.URL, srv.Client(), cookie(token)); err != nil {
		t.Fatalf("the stream ended with %v, want a clean end", err)
	}
	lines := logs.about(getMe)
	if len(lines) != 1 || lines[0].msg != endedWithSession {
		t.Errorf("the lines of the stream's end are %v, want one of %q", lines, endedWithSession)
	}
}

// ---- the sign-in endpoints' rate limit ----

func TestRenewingAndSigningOutElsewhereCountAgainstTheSignInLimit(t *testing.T) {
	t.Parallel()
	for name, paths := range map[string][]string{
		"renewing":              {auth.RenewSessionPath, auth.RenewSessionPath, auth.RenewSessionPath},
		"signing out elsewhere": {auth.SignOutElsewherePath, auth.SignOutElsewherePath, auth.SignOutElsewherePath},
		"shared with sign-out":  {auth.SignOutPath, auth.RenewSessionPath, auth.SignOutElsewherePath},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAccounts(t, nil)
			limits := generous()
			limits.SignIn = slow(2)
			srv, _ := apiServer(t, a, limits, ratelimit.Proxies{})
			token, _ := a.signIn("sub-1", "one@example.test", "One")

			var got []int
			for i, path := range paths {
				held := token
				// Signing out with no cookie, so that the session stays for
				// the calls that follow.
				if path == auth.SignOutPath {
					held = ""
				}
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header = cookie(held)
				res, err := srv.Client().Do(req)
				if err != nil {
					t.Fatalf("call %d: %v", i, err)
				}
				_ = res.Body.Close()
				got = append(got, res.StatusCode)
				if res.StatusCode == http.StatusTooManyRequests && len(res.Cookies()) != 0 {
					t.Errorf("a refused call set a cookie")
				}
			}
			want := fmt.Sprint([]int{http.StatusNoContent, http.StatusNoContent, http.StatusTooManyRequests})
			if fmt.Sprint(got) != want {
				t.Errorf("answers %v, want %s", got, want)
			}
		})
	}
}
