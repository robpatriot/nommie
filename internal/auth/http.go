package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// The paths of the sign-in endpoints. They are plain HTTP and not calls of
// the API, because the browser navigates to them. The callback is named for
// its provider: a second provider would have an address of its own, which
// keeps one provider's answer from being taken for another's.
const (
	SignInPath   = "/api/auth/sign-in"
	CallbackPath = "/api/auth/callback/google"
	SignOutPath  = "/api/auth/sign-out"
	// RenewSessionPath and SignOutElsewherePath, called in that order, sign a
	// person out everywhere but in the browser that calls them. They are two
	// so that the browser holds its new session before the old one ends: the
	// old one's streams would otherwise be opened again with it, and refused.
	RenewSessionPath     = "/api/auth/renew-session"
	SignOutElsewherePath = "/api/auth/sign-out-elsewhere"

	// ReturnParam is the query parameter of SignInPath that names the page
	// to come back to.
	ReturnParam = "return_to"
	// ErrorParam is the query parameter that tells the home page why a
	// sign-in did not succeed. Its values are the SignInError constants.
	ErrorParam = "sign_in_error"

	// SessionCookie holds the session's token. cookieNameAt gives the name
	// it goes by on a site.
	SessionCookie = "nommie_session"
	// attemptCookie holds a sign-in in progress, between leaving for the
	// identity provider and coming back. cookieNameAt gives the name it goes
	// by on a site.
	attemptCookie   = "nommie_sign_in"
	attemptLifetime = 10 * time.Minute
	// HostPrefix makes a browser accept a cookie only from this exact host
	// over an encrypted connection. Without it another site on a sibling
	// domain, or anyone on the network path of a plain-http request, could
	// plant a sign-in attempt of their own and sign a person in as someone
	// else. Browsers honour it only on cookies that are Secure, so a
	// plain-http site, which is only ever this machine, goes without.
	HostPrefix = "__Host-"

	// providerTimeout bounds each call to the identity provider.
	providerTimeout = 10 * time.Second

	// databaseTimeout bounds each visit to the database made outside the
	// API's calls: the look-up of a request's session, which comes before
	// every call and stream, and the work of the sign-in endpoints. Each is a few small statements, so one that takes
	// this long is waiting on a database that has stopped answering, and
	// holds a connection the others need. It has no test: one needs a
	// database that accepts a connection and never answers, and a test may
	// not wait three real seconds.
	databaseTimeout = 3 * time.Second
)

// The reasons a sign-in did not succeed, as the home page receives them.
const (
	// SignInCancelled: the person declined at the identity provider.
	SignInCancelled = "cancelled"
	// SignInRestricted: the allowlist does not let the person sign up.
	SignInRestricted = "restricted"
	// SignInUnverified: the identity provider has not verified their email.
	SignInUnverified = "unverified"
	// SignInFailed: anything else. Trying again may work.
	SignInFailed = "failed"
)

// Register adds the sign-in endpoints to mux. Serve mux through Middleware.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+SignInPath, s.handleSignIn)
	mux.HandleFunc("GET "+CallbackPath, s.handleCallback)
	mux.HandleFunc("POST "+SignOutPath, s.handleSignOut)
	mux.HandleFunc("POST "+RenewSessionPath, s.handleRenewSession)
	mux.HandleFunc("POST "+SignOutElsewherePath, s.handleSignOutElsewhere)
}

type userKey struct{}

// resolved is what Middleware learned about a request's user. session is the
// hash of their session, and means nothing when err is set.
type resolved struct {
	user    storage.User
	session storage.TokenHash
	err     error
}

// Middleware refuses a request from another site that could change
// something, then works out who the request is from, for UserFrom and SessionFrom.
// It refuses nobody for being signed out: each call decides whether it needs
// a user.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return s.origin.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := s.sessionToken(r)
		user, err := s.authenticateWithin(r.Context(), token)
		ctx := context.WithValue(r.Context(), userKey{}, resolved{user: user, session: hashToken(token), err: err})
		next.ServeHTTP(w, r.WithContext(ctx))
	}))
}

// authenticateWithin is Authenticate with a time limit, so that a database
// that has stopped answering holds no request up for longer. Running out of
// it is an error like any other: the session could not be looked up.
func (s *Service) authenticateWithin(ctx context.Context, token string) (storage.User, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	return s.Authenticate(ctx, token, time.Now())
}

// UserFrom returns the signed-in user of a request that came through
// Middleware. The error is ErrSignedOut when nobody is signed in. Any other
// error means the session could not be looked up: answer that as
// unavailable, never as signed out.
func UserFrom(ctx context.Context) (storage.User, error) {
	r, ok := ctx.Value(userKey{}).(resolved)
	if !ok {
		return storage.User{}, errors.New("the request did not come through the auth middleware")
	}
	return r.user, r.err
}

// SessionFrom returns the hash that the session of a request that came
// through Middleware is stored under. Its errors are UserFrom's.
func SessionFrom(ctx context.Context) (storage.TokenHash, error) {
	if _, err := UserFrom(ctx); err != nil {
		return storage.TokenHash{}, err
	}
	return ctx.Value(userKey{}).(resolved).session, nil
}

// SessionCookieName returns the name the session cookie goes by on the site
// at publicURL.
func SessionCookieName(publicURL string) string {
	return cookieNameAt(publicURL, SessionCookie)
}

// cookieNameAt returns the name a cookie goes by on the site at publicURL.
// On an https site it carries HostPrefix and nothing else.
//
// On a plain-http site, which is only ever this machine, it ends with the
// site's port. A browser keeps one set of cookies for a host whatever the
// port, so two sites on localhost would otherwise replace each other's
// cookies and sign each other's people out.
func cookieNameAt(publicURL, name string) string {
	if strings.HasPrefix(publicURL, "https://") {
		return HostPrefix + name
	}
	if u, err := url.Parse(publicURL); err == nil && u.Port() != "" {
		return name + "_" + u.Port()
	}
	return name
}

// cookieName returns the name a cookie goes by on this site.
func (s *Service) cookieName(name string) string {
	return cookieNameAt(s.cfg.PublicURL, name)
}

func (s *Service) sessionToken(r *http.Request) string {
	c, err := r.Cookie(s.cookieName(SessionCookie))
	if err != nil {
		return ""
	}
	return c.Value
}

// An attempt is a sign-in in progress.
type attempt struct {
	// State ties the callback to this browser's attempt, Nonce ties the
	// identity token to it, and Verifier proves to the identity provider
	// that the code is redeemed by whoever asked for it (PKCE).
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	ReturnTo string `json:"return_to"`
}

func (s *Service) handleSignIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, err := s.discover(r.Context())
	if err != nil {
		s.log.ErrorContext(r.Context(), "reaching the identity provider", "error", err)
		s.fail(w, r, SignInFailed)
		return
	}
	a := attempt{
		State:    rand.Text(),
		Nonce:    rand.Text(),
		Verifier: oauth2.GenerateVerifier(),
		ReturnTo: ReturnAddress(r.URL.Query().Get(ReturnParam)),
	}
	encoded, err := json.Marshal(a)
	if err != nil {
		panic(fmt.Sprintf("auth: encoding a sign-in attempt: %v", err))
	}
	http.SetCookie(w, &http.Cookie{
		Name:  s.cookieName(attemptCookie),
		Value: base64.RawURLEncoding.EncodeToString(encoded),
		// The whole site, which HostPrefix requires.
		Path:     "/",
		MaxAge:   int(attemptLifetime.Seconds()),
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, p.oauth.AuthCodeURL(a.State, oidc.Nonce(a.Nonce), oauth2.S256ChallengeOption(a.Verifier)), http.StatusFound)
}

func (s *Service) handleCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	// An attempt is used once, whatever comes of it.
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(attemptCookie), Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})

	a, ok := s.readAttempt(r)
	query := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(a.State)) != 1 {
		s.log.InfoContext(ctx, "sign-in callback matches no attempt")
		s.fail(w, r, SignInFailed)
		return
	}
	if reason := query.Get("error"); reason != "" {
		if reason == "access_denied" {
			s.fail(w, r, SignInCancelled)
			return
		}
		s.log.WarnContext(ctx, "the identity provider refused a sign-in", "reason", reason)
		s.fail(w, r, SignInFailed)
		return
	}

	identity, err := s.redeem(ctx, query.Get("code"), a)
	if err != nil {
		s.log.WarnContext(ctx, "redeeming a sign-in", "error", err)
		s.fail(w, r, SignInFailed)
		return
	}
	token, err := s.signInWithin(ctx, identity, s.sessionToken(r))
	switch {
	case errors.Is(err, ErrRestricted):
		s.fail(w, r, SignInRestricted)
		return
	case errors.Is(err, ErrUnverified):
		s.fail(w, r, SignInUnverified)
		return
	case err != nil:
		s.log.ErrorContext(ctx, "signing in", "error", err)
		s.fail(w, r, SignInFailed)
		return
	}
	s.setSessionCookie(w, token, AbsoluteLifetime)
	http.Redirect(w, r, a.ReturnTo, http.StatusSeeOther)
}

// setSessionCookie gives the browser a session's token to keep for lifetime.
func (s *Service) setSessionCookie(w http.ResponseWriter, token string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:  s.cookieName(SessionCookie),
		Value: token,
		Path:  "/",
		// Zero would leave the lifetime out, and the browser would then keep
		// the cookie for as long as it runs.
		MaxAge:   max(1, int(lifetime.Seconds())),
		HttpOnly: true,
		Secure:   s.secure,
		// Lax and not Strict: a link to a game from another site must
		// arrive signed in.
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) handleSignOut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.signOutWithin(r.Context(), s.sessionToken(r)); err != nil {
		// The cookie is kept, so that signing out can be tried again and
		// the session does not live on unseen.
		s.log.ErrorContext(r.Context(), "signing out", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(SessionCookie), Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleRenewSession(w http.ResponseWriter, r *http.Request) {
	s.withSession(w, r, "renewing a session", func(ctx context.Context, user engine.PlayerID, session storage.TokenHash) error {
		now := time.Now()
		token, expiresAt, err := s.Renew(ctx, user, session, now)
		if err != nil {
			return err
		}
		s.setSessionCookie(w, token, expiresAt.Sub(now))
		return nil
	})
}

func (s *Service) handleSignOutElsewhere(w http.ResponseWriter, r *http.Request) {
	s.withSession(w, r, "signing out elsewhere", func(ctx context.Context, user engine.PlayerID, session storage.TokenHash) error {
		return s.SignOutElsewhere(ctx, user, session, time.Now())
	})
}

// withSession runs do, within databaseTimeout, for the user and the session
// of the request, and answers: 204 when it succeeds, 401 when nobody is
// signed in, and 503 when anything else goes wrong. do sets no cookie when it
// fails. doing is for the logs.
func (s *Service) withSession(w http.ResponseWriter, r *http.Request, doing string, do func(context.Context, engine.PlayerID, storage.TokenHash) error) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()
	user, err := UserFrom(ctx)
	if err == nil {
		var session storage.TokenHash
		if session, err = SessionFrom(ctx); err == nil {
			err = do(ctx, user.ID, session)
		}
	}
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrSignedOut):
		w.WriteHeader(http.StatusUnauthorized)
	default:
		s.log.ErrorContext(ctx, doing, "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}

// signInWithin is SignIn with a time limit. The calls to the identity
// provider that come before it have limits of their own.
func (s *Service) signInWithin(ctx context.Context, identity Identity, replaces string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	token, _, err := s.SignIn(ctx, identity, time.Now(), replaces)
	return token, err
}

// signOutWithin is SignOut with a time limit.
func (s *Service) signOutWithin(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	return s.SignOut(ctx, token)
}

// fail sends the browser to the home page with the reason.
func (s *Service) fail(w http.ResponseWriter, r *http.Request, reason string) {
	http.Redirect(w, r, "/?"+url.Values{ErrorParam: {reason}}.Encode(), http.StatusSeeOther)
}

func (s *Service) readAttempt(r *http.Request) (attempt, bool) {
	c, err := r.Cookie(s.cookieName(attemptCookie))
	if err != nil {
		return attempt{}, false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return attempt{}, false
	}
	var a attempt
	if err := json.Unmarshal(decoded, &a); err != nil || a.State == "" || a.Nonce == "" || a.Verifier == "" {
		return attempt{}, false
	}
	// The cookie is the browser's to edit.
	a.ReturnTo = ReturnAddress(a.ReturnTo)
	return a, true
}

// discover returns the identity provider's endpoints and keys, asking for
// them until a call succeeds. A failure is not remembered: the next call
// asks again.
//
// The lock is not held while asking. Calls that arrive together before the
// first answer each ask for themselves, which is harmless; holding it would
// queue every sign-in behind a provider that is slow to answer.
func (s *Service) discover(ctx context.Context) (*provider, error) {
	s.mu.Lock()
	known := s.provider
	s.mu.Unlock()
	if known != nil {
		return known, nil
	}
	found, err := oidc.NewProvider(oidc.ClientContext(ctx, s.client), s.cfg.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("discovering the identity provider: %w", err)
	}
	discovered := &provider{
		oauth: oauth2.Config{
			ClientID:     s.cfg.ClientID,
			ClientSecret: s.cfg.ClientSecret,
			Endpoint:     found.Endpoint(),
			RedirectURL:  s.cfg.PublicURL + CallbackPath,
			Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier: found.Verifier(&oidc.Config{ClientID: s.cfg.ClientID}),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.provider == nil {
		s.provider = discovered
	}
	return s.provider, nil
}

// redeem exchanges the code the identity provider sent back for the
// identity it vouches for, and checks that the answer belongs to this
// attempt.
func (s *Service) redeem(ctx context.Context, code string, a attempt) (Identity, error) {
	if code == "" {
		return Identity{}, errors.New("the callback carries no code")
	}
	p, err := s.discover(ctx)
	if err != nil {
		return Identity{}, err
	}
	ctx = oidc.ClientContext(ctx, s.client)
	tokens, err := p.oauth.Exchange(ctx, code, oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return Identity{}, fmt.Errorf("exchanging the code: %w", err)
	}
	raw, ok := tokens.Extra("id_token").(string)
	if !ok {
		return Identity{}, errors.New("the answer carries no identity token")
	}
	// Checks the signature, the issuer, the audience and the expiry.
	idToken, err := p.verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("verifying the identity token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(a.Nonce)) != 1 {
		return Identity{}, errors.New("the identity token belongs to another attempt")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("reading the identity token: %w", err)
	}
	return Identity{
		Subject:       idToken.Subject,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
	}, nil
}
