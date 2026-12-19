package fakeidp_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/fakeidp"
)

const (
	issuer   = "http://idp.test"
	verifier = "a-long-enough-pkce-verifier-for-the-tests-0123456789"
)

var (
	clientA = fakeidp.Client{ID: "client-a", Secret: "secret-a", RedirectURL: "https://a.test/callback"}
	clientB = fakeidp.Client{ID: "client-b", Secret: "secret-b", RedirectURL: "https://b.test/login/cb"}
)

func newProvider(t *testing.T) *fakeidp.Provider {
	t.Helper()
	p, err := fakeidp.New(issuer, clientA, clientB)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// authorize sends an authorization request and returns the response. When
// nonce is empty none is sent.
func authorize(p *fakeidp.Provider, id, redirect, nonce string) *httptest.ResponseRecorder {
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {id},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {"openid email"},
		"state":                 {"st"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	if nonce != "" {
		q.Set("nonce", nonce)
	}
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/authorize?"+q.Encode(), nil))
	return rec
}

// issueCode scripts a sign-in and returns the code issued to client c.
func issueCode(t *testing.T, p *fakeidp.Provider, c fakeidp.Client, nonce string) string {
	t.Helper()
	p.SignInNext(fakeidp.Identity{Email: "who@example.test", EmailVerified: true})
	rec := authorize(p, c.ID, c.RedirectURL, nonce)
	if rec.Code != http.StatusFound {
		t.Fatalf("authorize status %d, body %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got := loc.Scheme + "://" + loc.Host + loc.Path; got != c.RedirectURL {
		t.Fatalf("returned to %q, want %q", got, c.RedirectURL)
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in %q", loc)
	}
	return code
}

// redeem posts to the token endpoint with the id and secret in the form.
func redeem(p *fakeidp.Provider, id, secret, code, redirect string) *httptest.ResponseRecorder {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"code_verifier": {verifier},
		"client_id":     {id},
		"client_secret": {secret},
	}
	req := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return body.Error
}

func audience(t *testing.T, rec *httptest.ResponseRecorder) any {
	t.Helper()
	var body struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(body.IDToken, ".")
	if len(parts) != 3 {
		t.Fatalf("id_token %q is not a JWT", body.IDToken)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}
	return claims["aud"]
}

func TestEachClientSignsInWithItsOwnAudience(t *testing.T) {
	p := newProvider(t)
	for _, c := range []fakeidp.Client{clientA, clientB} {
		code := issueCode(t, p, c, "n1")
		rec := redeem(p, c.ID, c.Secret, code, c.RedirectURL)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: token status %d, body %s", c.ID, rec.Code, rec.Body)
		}
		if aud := audience(t, rec); aud != c.ID {
			t.Errorf("%s: aud = %v", c.ID, aud)
		}
	}
}

func TestBasicHeaderAuthenticatesEachClient(t *testing.T) {
	p := newProvider(t)
	for _, c := range []fakeidp.Client{clientA, clientB} {
		code := issueCode(t, p, c, "n")
		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"redirect_uri":  {c.RedirectURL},
			"code_verifier": {verifier},
		}
		req := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetBasicAuth(c.ID, c.Secret)
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d, body %s", c.ID, rec.Code, rec.Body)
		}
	}
}

func TestAuthorizeRefusesAnotherClientsReturnAddress(t *testing.T) {
	p := newProvider(t)
	pairs := [][2]fakeidp.Client{{clientA, clientB}, {clientB, clientA}}
	for _, pair := range pairs {
		// A scripted sign-in must not be consumed or answered.
		p.SignInNext(fakeidp.Identity{Email: "who@example.test", EmailVerified: true})
		rec := authorize(p, pair[0].ID, pair[1].RedirectURL, "n")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s with %s's address: status %d", pair[0].ID, pair[1].ID, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Errorf("redirected to %q", loc)
		}
	}
}

func TestCodeRedeemedByTheOtherClientIsSpent(t *testing.T) {
	for name, redirectOf := range map[string]func(owner, other fakeidp.Client) string{
		"other's return address": func(_, other fakeidp.Client) string { return other.RedirectURL },
		"owner's return address": func(owner, _ fakeidp.Client) string { return owner.RedirectURL },
	} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			code := issueCode(t, p, clientA, "n")
			rec := redeem(p, clientB.ID, clientB.Secret, code, redirectOf(clientA, clientB))
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_grant" {
				t.Fatalf("other client: status %d, body %s", rec.Code, rec.Body)
			}
			rec = redeem(p, clientA.ID, clientA.Secret, code, clientA.RedirectURL)
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_grant" {
				t.Fatalf("owner after the attempt: status %d, body %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestTokenRefusesAnotherClientsSecret(t *testing.T) {
	p := newProvider(t)
	pairs := [][2]fakeidp.Client{{clientA, clientB}, {clientB, clientA}}
	for _, pair := range pairs {
		code := issueCode(t, p, pair[0], "n")
		rec := redeem(p, pair[0].ID, pair[1].Secret, code, pair[0].RedirectURL)
		if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_client" {
			t.Errorf("%s with %s's secret: status %d, body %s", pair[0].ID, pair[1].ID, rec.Code, rec.Body)
		}
	}
}

func TestNewRefusesNoClientAndDuplicateIDs(t *testing.T) {
	if p, err := fakeidp.New(issuer); err == nil {
		t.Errorf("no client accepted, provider %v", p)
	}
	dup := fakeidp.Client{ID: clientA.ID, Secret: "other", RedirectURL: "https://other.test/cb"}
	if p, err := fakeidp.New(issuer, clientA, dup); err == nil {
		t.Errorf("duplicate id accepted, provider %v", p)
	}
	if _, err := fakeidp.New(issuer, clientA); err != nil {
		t.Errorf("one client refused: %v", err)
	}
}

func TestSignInWithNoNonce(t *testing.T) {
	p := newProvider(t)
	for _, c := range []fakeidp.Client{clientA, clientB} {
		code := issueCode(t, p, c, "")
		rec := redeem(p, c.ID, c.Secret, code, c.RedirectURL)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, body %s", c.ID, rec.Code, rec.Body)
		}
		if aud := audience(t, rec); aud != c.ID {
			t.Errorf("%s: aud = %v", c.ID, aud)
		}
	}
}
