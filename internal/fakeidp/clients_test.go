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

var client = fakeidp.Client{ID: "client-a", Secret: "secret-a", RedirectURL: "https://a.test/callback"}

func newProvider(t *testing.T) *fakeidp.Provider {
	t.Helper()
	p, err := fakeidp.New(issuer, client)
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

// issueCode scripts a sign-in and returns the code issued to the client.
func issueCode(t *testing.T, p *fakeidp.Provider, nonce string) string {
	t.Helper()
	p.SignInNext(fakeidp.Identity{Email: "who@example.test", EmailVerified: true})
	rec := authorize(p, client.ID, client.RedirectURL, nonce)
	if rec.Code != http.StatusFound {
		t.Fatalf("authorize status %d, body %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got := loc.Scheme + "://" + loc.Host + loc.Path; got != client.RedirectURL {
		t.Fatalf("returned to %q, want %q", got, client.RedirectURL)
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in %q", loc)
	}
	return code
}

// redemption is the form of a request to the token endpoint, with no client
// authentication.
func redemption(code, redirect, codeVerifier string) url.Values {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"code_verifier": {codeVerifier},
	}
}

func post(p *fakeidp.Provider, form url.Values, basic *fakeidp.Client) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basic != nil {
		req.SetBasicAuth(basic.ID, basic.Secret)
	}
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	return rec
}

// redeem posts to the token endpoint with the id and secret in the form.
func redeem(p *fakeidp.Provider, id, secret, code, redirect string) *httptest.ResponseRecorder {
	form := redemption(code, redirect, verifier)
	form.Set("client_id", id)
	form.Set("client_secret", secret)
	return post(p, form, nil)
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

func TestTheClientSignsInWithItsOwnAudience(t *testing.T) {
	for name, nonce := range map[string]string{"a nonce": "n1", "no nonce": ""} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			code := issueCode(t, p, nonce)
			rec := redeem(p, client.ID, client.Secret, code, client.RedirectURL)
			if rec.Code != http.StatusOK {
				t.Fatalf("token status %d, body %s", rec.Code, rec.Body)
			}
			if aud := audience(t, rec); aud != client.ID {
				t.Errorf("aud = %v, want %s", aud, client.ID)
			}
		})
	}
}

func TestBasicHeaderAuthenticatesTheClient(t *testing.T) {
	p := newProvider(t)
	code := issueCode(t, p, "n")
	rec := post(p, redemption(code, client.RedirectURL, verifier), &client)
	if rec.Code != http.StatusOK {
		t.Errorf("status %d, body %s", rec.Code, rec.Body)
	}
}

func TestAuthorizeRefusesAnotherIDOrReturnAddress(t *testing.T) {
	for name, asked := range map[string]struct{ id, redirect string }{
		"another id":             {"client-b", client.RedirectURL},
		"another return address": {client.ID, "https://b.test/login/cb"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			p.SignInNext(fakeidp.Identity{Email: "who@example.test", EmailVerified: true})
			rec := authorize(p, asked.id, asked.redirect, "n")
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if loc := rec.Header().Get("Location"); loc != "" {
				t.Errorf("redirected to %q", loc)
			}
		})
	}
}

func TestTokenRefusesAnotherIDOrSecret(t *testing.T) {
	for name, given := range map[string]fakeidp.Client{
		"another id":     {ID: "client-b", Secret: client.Secret},
		"another secret": {ID: client.ID, Secret: "secret-b"},
		"no secret":      {ID: client.ID},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			code := issueCode(t, p, "n")
			rec := redeem(p, given.ID, given.Secret, code, client.RedirectURL)
			if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_client" {
				t.Errorf("in the form: status %d, body %s", rec.Code, rec.Body)
			}
			rec = post(p, redemption(code, client.RedirectURL, verifier), &given)
			if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_client" {
				t.Errorf("in the header: status %d, body %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestAFailedAttemptSpendsTheCode(t *testing.T) {
	for name, attempt := range map[string]struct{ redirect, verifier string }{
		"another return address": {"https://b.test/login/cb", verifier},
		"another verifier":       {client.RedirectURL, "another-pkce-verifier-that-does-not-match-0123456789"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			code := issueCode(t, p, "n")
			rec := post(p, redemption(code, attempt.redirect, attempt.verifier), &client)
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_grant" {
				t.Fatalf("the attempt: status %d, body %s", rec.Code, rec.Body)
			}
			rec = redeem(p, client.ID, client.Secret, code, client.RedirectURL)
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_grant" {
				t.Errorf("after the attempt: status %d, body %s", rec.Code, rec.Body)
			}
		})
	}
}
