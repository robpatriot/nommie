// Package fakeidp is a small OpenID Connect identity provider that signs in
// whoever it is told to. It stands in for Google in tests and in local
// development, so that the server's sign-in runs unchanged against it and
// holds no code for either.
//
// It checks what a correct client must send (the client's id and secret,
// the redirect address, PKCE, single use of a code), and can be told to
// misbehave, to prove that the server checks what it must.
//
// It vouches for anyone, so it must never be reachable from outside the
// machine. The server is not allowed to import it; a lint rule says so.
package fakeidp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Client is a client the provider serves.
type Client struct {
	ID     string
	Secret string
	// RedirectURL is the only address a sign-in may return to.
	RedirectURL string
}

// Identity is a person the provider vouches for.
type Identity struct {
	// Subject is the provider's id for the account. Empty means one derived
	// from the email, the same every time for the same email.
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// A Fault is one way the provider can misbehave during a sign-in.
type Fault int

const (
	// Denied: the person declines; the provider returns to the client with
	// the error access_denied and no code.
	Denied Fault = iota + 1
	// ServerError: the provider returns to the client with the error
	// server_error and no code.
	ServerError
	// WrongNonce: the identity token carries a nonce the client did not
	// send.
	WrongNonce
	// WrongAudience: the identity token is addressed to another client.
	WrongAudience
	// WrongIssuer: the identity token names another issuer.
	WrongIssuer
	// Expired: the identity token expired an hour ago.
	Expired
	// BadSignature: the identity token is signed with a key the provider
	// does not publish.
	BadSignature
	// NoIDToken: the token endpoint answers without an identity token.
	NoIDToken
	// TokenEndpointDown: the token endpoint answers 500.
	TokenEndpointDown
)

// Provider is the identity provider. It is an http.Handler serving the
// discovery document, the keys, and the authorization and token endpoints.
type Provider struct {
	issuer  string
	clients map[string]Client
	key     *ecdsa.PrivateKey
	// rogue signs the tokens of the BadSignature fault.
	rogue *ecdsa.PrivateKey
	mux   *http.ServeMux

	mu     sync.Mutex
	next   []scripted
	grants map[string]grant
}

type scripted struct {
	identity Identity
	faults   []Fault
}

// A grant is what a code can be redeemed for.
type grant struct {
	// client is the id of the client the code was issued to, the only one
	// that may redeem it.
	client    string
	identity  Identity
	faults    []Fault
	nonce     string
	challenge string
}

// New returns a provider whose issuer is the given URL: the address it is
// served at, with no trailing slash, serving one client or more, each with
// an id of its own. Each provider has its own signing key.
func New(issuer string, clients ...Client) (*Provider, error) {
	if len(clients) == 0 {
		return nil, errors.New("a provider needs a client")
	}
	byID := make(map[string]Client, len(clients))
	for _, c := range clients {
		if _, dup := byID[c.ID]; dup {
			return nil, fmt.Errorf("two clients have the id %q", c.ID)
		}
		byID[c.ID] = c
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generating the signing key: %w", err)
	}
	rogue, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generating the rogue key: %w", err)
	}
	p := &Provider{
		issuer:  strings.TrimSuffix(issuer, "/"),
		clients: byID,
		key:     key,
		rogue:   rogue,
		mux:     http.NewServeMux(),
		grants:  map[string]grant{},
	}
	p.mux.HandleFunc("GET /.well-known/openid-configuration", p.handleDiscovery)
	p.mux.HandleFunc("GET /keys", p.handleKeys)
	p.mux.HandleFunc("GET /authorize", p.handleAuthorize)
	p.mux.HandleFunc("POST /authorize", p.handleAuthorize)
	p.mux.HandleFunc("POST /token", p.handleToken)
	return p, nil
}

// SignInNext scripts the next sign-in: the next request to the
// authorization endpoint is answered at once as this person, with these
// faults, and no form is shown. Calls queue up, one sign-in each.
//
// With nothing scripted the endpoint shows a form that asks who to sign in.
func (p *Provider) SignInNext(identity Identity, faults ...Fault) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next = append(p.next, scripted{identity: identity, faults: faults})
}

func (p *Provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mux.ServeHTTP(w, r)
}

func (p *Provider) handleDiscovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                p.issuer,
		"authorization_endpoint":                p.issuer + "/authorize",
		"token_endpoint":                        p.issuer + "/token",
		"jwks_uri":                              p.issuer + "/keys",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"ES256"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
	})
}

func (p *Provider) handleKeys(w http.ResponseWriter, _ *http.Request) {
	x, y, err := coordinates(&p.key.PublicKey)
	if err != nil {
		http.Error(w, "the signing key cannot be published", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"keys": []map[string]string{{
			"kty": "EC", "crv": "P-256", "alg": "ES256", "use": "sig", "kid": keyID,
			"x": base64.RawURLEncoding.EncodeToString(x),
			"y": base64.RawURLEncoding.EncodeToString(y),
		}},
	})
}

const keyID = "fake"

var form = template.Must(template.New("form").Parse(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Fake sign-in</title></head>
<body>
<h1>Fake sign-in</h1>
<p>Development only. Sign in as anyone: an email not seen before is a new person.</p>
<form method="post" action="{{.}}">
<p><label>Email <input type="email" name="email" required autofocus></label></p>
<p><label>Name <input type="text" name="name"></label> (optional)</p>
<p><label><input type="checkbox" name="unverified" value="1"> Email not verified</label></p>
<p><button type="submit" name="decision" value="allow">Sign in</button>
<button type="submit" name="decision" value="deny" formnovalidate>Cancel</button></p>
</form>
</body>
</html>
`))

// handleAuthorize is the authorization endpoint. A request that is not what
// a correct client sends is answered 400 and goes nowhere, as a real
// provider answers a client it does not trust.
func (p *Provider) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	client, known := p.clients[q.Get("client_id")]
	switch {
	case !known:
		http.Error(w, "unknown client_id", http.StatusBadRequest)
		return
	case q.Get("redirect_uri") != client.RedirectURL:
		http.Error(w, "redirect_uri is not registered", http.StatusBadRequest)
		return
	case q.Get("response_type") != "code":
		http.Error(w, "response_type must be code", http.StatusBadRequest)
		return
	case !slices.Contains(strings.Fields(q.Get("scope")), "openid"):
		http.Error(w, "scope must include openid", http.StatusBadRequest)
		return
	case q.Get("state") == "":
		http.Error(w, "state is required", http.StatusBadRequest)
		return
	case q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256":
		http.Error(w, "a PKCE challenge with method S256 is required", http.StatusBadRequest)
		return
	}

	var who scripted
	status := http.StatusFound
	if r.Method == http.MethodPost {
		// The form, filled in by a person or by a program.
		if err := r.ParseForm(); err != nil {
			http.Error(w, "unreadable form", http.StatusBadRequest)
			return
		}
		who.identity = Identity{
			Subject:       r.PostForm.Get("subject"),
			Email:         r.PostForm.Get("email"),
			EmailVerified: r.PostForm.Get("unverified") == "",
			Name:          r.PostForm.Get("name"),
		}
		if r.PostForm.Get("decision") == "deny" {
			who.faults = []Fault{Denied}
		} else if who.identity.Email == "" {
			http.Error(w, "email is required", http.StatusBadRequest)
			return
		}
		status = http.StatusSeeOther
	} else {
		p.mu.Lock()
		if len(p.next) == 0 {
			p.mu.Unlock()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = form.Execute(w, r.URL.RequestURI())
			return
		}
		who = p.next[0]
		p.next = p.next[1:]
		p.mu.Unlock()
	}

	back, err := url.Parse(client.RedirectURL)
	if err != nil {
		http.Error(w, "the registered redirect_uri is malformed", http.StatusInternalServerError)
		return
	}
	answer := back.Query()
	answer.Set("state", q.Get("state"))
	switch {
	case slices.Contains(who.faults, Denied):
		answer.Set("error", "access_denied")
	case slices.Contains(who.faults, ServerError):
		answer.Set("error", "server_error")
	default:
		code := rand.Text()
		p.mu.Lock()
		p.grants[code] = grant{
			client:    client.ID,
			identity:  who.identity,
			faults:    who.faults,
			nonce:     q.Get("nonce"),
			challenge: q.Get("code_challenge"),
		}
		p.mu.Unlock()
		answer.Set("code", code)
	}
	back.RawQuery = answer.Encode()
	http.Redirect(w, r, back.String(), status)
}

func (p *Provider) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	id, secret, ok := r.BasicAuth()
	if ok {
		// The standard has the two parts form-encoded inside the header.
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	client, known := p.clients[id]
	if !known || subtle.ConstantTimeCompare([]byte(secret), []byte(client.Secret)) != 1 {
		tokenError(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	if r.PostForm.Get("grant_type") != "authorization_code" {
		tokenError(w, http.StatusBadRequest, "unsupported_grant_type")
		return
	}

	// A code is spent by its first use, whether or not that use succeeds.
	code := r.PostForm.Get("code")
	p.mu.Lock()
	g, issued := p.grants[code]
	delete(p.grants, code)
	p.mu.Unlock()
	challenge := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	switch {
	case !issued,
		g.client != client.ID,
		r.PostForm.Get("redirect_uri") != client.RedirectURL,
		base64.RawURLEncoding.EncodeToString(challenge[:]) != g.challenge:
		tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	case slices.Contains(g.faults, TokenEndpointDown):
		tokenError(w, http.StatusInternalServerError, "server_error")
		return
	}

	answer := map[string]any{
		"access_token": rand.Text(),
		"token_type":   "Bearer",
		"expires_in":   3600,
	}
	if !slices.Contains(g.faults, NoIDToken) {
		idToken, err := p.idToken(g, time.Now())
		if err != nil {
			tokenError(w, http.StatusInternalServerError, "server_error")
			return
		}
		answer["id_token"] = idToken
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, answer)
}

// idToken returns the signed identity token for a grant, with its faults.
func (p *Provider) idToken(g grant, now time.Time) (string, error) {
	has := func(f Fault) bool { return slices.Contains(g.faults, f) }
	subject := g.identity.Subject
	if subject == "" {
		sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(g.identity.Email))))
		subject = "fake-" + hex.EncodeToString(sum[:10])
	}
	claims := map[string]any{
		"iss":            p.issuer,
		"sub":            subject,
		"aud":            g.client,
		"iat":            now.Unix(),
		"exp":            now.Add(time.Hour).Unix(),
		"nonce":          g.nonce,
		"email":          g.identity.Email,
		"email_verified": g.identity.EmailVerified,
	}
	if g.identity.Name != "" {
		claims["name"] = g.identity.Name
	}
	if has(WrongNonce) {
		claims["nonce"] = rand.Text()
	}
	if has(WrongAudience) {
		claims["aud"] = "another-client"
	}
	if has(WrongIssuer) {
		claims["iss"] = "https://another-issuer.example"
	}
	if has(Expired) {
		claims["iat"] = now.Add(-2 * time.Hour).Unix()
		claims["exp"] = now.Add(-time.Hour).Unix()
	}
	key := p.key
	if has(BadSignature) {
		key = p.rogue
	}
	return sign(key, claims)
}

// sign returns claims as a JSON Web Token signed with ES256.
func sign(key *ecdsa.PrivateKey, claims map[string]any) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT", "kid": keyID})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", err
	}
	// The signature is the two numbers, each as 32 bytes.
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// coordinates returns the two 32-byte coordinates of a P-256 public key.
func coordinates(key *ecdsa.PublicKey) (x, y []byte, err error) {
	// The uncompressed form: one byte that says so, then the coordinates.
	point, err := key.Bytes()
	if err != nil {
		return nil, nil, err
	}
	return point[1:33], point[33:], nil
}

func tokenError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
