package deployscripts_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"
)

const (
	repoName = "owner/nommie-backend"
	digestA  = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// asker runs deploy/scripts/ask-registry as installed in a temporary folder.
type asker struct {
	script string
	home   string
}

func newAsker(tb testing.TB) *asker {
	tb.Helper()
	dir := tb.TempDir()
	return &asker{script: installScript(tb, dir, "ask-registry"), home: tb.TempDir()}
}

func (a *asker) ask(args []string, extraEnv ...string) result {
	return run(a.home, baseEnv(a.home, extraEnv...), "", a.script, args...)
}

func (a *asker) answer(image string, extraEnv ...string) string {
	res := a.ask([]string{image}, extraEnv...)
	if res.code != 0 {
		return fmt.Sprintf("exit %d: %s", res.code, res.stderr)
	}
	return strings.TrimSpace(res.stdout)
}

// hostOf is the address of a test server without its scheme.
func hostOf(srv *httptest.Server) string {
	return strings.TrimPrefix(strings.TrimPrefix(srv.URL, "https://"), "http://")
}

// statusHandler answers every request with one status. A 200 carries a digest.
func statusHandler(status int, digest string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if digest != "" {
			w.Header().Set("Docker-Content-Digest", digest)
		}
		w.WriteHeader(status)
	})
}

func serveHandler(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// closedAddress is an address on which nothing listens.
func closedAddress(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := hostOf(srv)
	srv.Close()
	return addr
}

// Criterion 1: each final status and its one-line answer.
func TestAskRegistryAnswers(t *testing.T) {
	t.Parallel()
	a := newAsker(t)
	cases := []struct {
		name   string
		status int
		header http.Header
		want   string
	}{
		{"200 with a digest", 200, nil, "present " + digestA},
		{"404", 404, nil, "absent"},
		{"401 with no challenge", 401, nil, "denied"},
		{"401 with a Basic challenge", 401, http.Header{"Www-Authenticate": {`Basic realm="x"`}}, "denied"},
		{"401 with a Bearer challenge naming no realm", 401, http.Header{"Www-Authenticate": {`Bearer service="x"`}}, "denied"},
		{"403", 403, nil, "denied"},
		{"429", 429, nil, "unknown"},
		{"500", 500, nil, "unknown"},
		{"502", 502, nil, "unknown"},
		{"503", 503, nil, "unknown"},
		{"400", 400, nil, "unknown"},
		{"302 with a location", 302, http.Header{"Location": {"http://127.0.0.1:1/elsewhere"}}, "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range c.header {
					w.Header()[k] = v
				}
				if c.status == 200 {
					w.Header().Set("Docker-Content-Digest", digestA)
				}
				w.WriteHeader(c.status)
			}))
			res := a.ask([]string{hostOf(srv) + "/" + repoName + ":tag"})
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if res.stdout != c.want+"\n" {
				t.Errorf("stdout %q; want one line %q", res.stdout, c.want)
			}
		})
	}
	t.Run("no connection", func(t *testing.T) {
		res := a.ask([]string{closedAddress(t) + "/" + repoName + ":tag"})
		if res.code != 0 || res.stdout != "unknown\n" {
			t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and unknown", res.code, res.stdout, res.stderr)
		}
	})
}

// Criterion 1 as a property: a status other than 200, 401, 403 and 404 is
// unknown, and a 200 gives back the digest sent.
func TestAskRegistryStatusProperty(t *testing.T) {
	t.Parallel()
	a := newAsker(t)
	rapid.Check(t, func(rt *rapid.T) {
		status := rapid.IntRange(201, 599).Filter(func(s int) bool {
			return s != 401 && s != 403 && s != 404
		}).Draw(rt, "status")
		srv := httptest.NewServer(statusHandler(status, ""))
		defer srv.Close()
		if got := a.answer(hostOf(srv) + "/" + repoName + ":tag"); got != "unknown" {
			rt.Fatalf("status %d: answer %q; want unknown", status, got)
		}

		digest := rapid.StringMatching(`sha256:[0-9a-f]{64}`).Draw(rt, "digest")
		ok := httptest.NewServer(statusHandler(200, digest))
		defer ok.Close()
		if got := a.answer(hostOf(ok) + "/" + repoName + ":tag"); got != "present "+digest {
			rt.Fatalf("answer %q; want present %s", got, digest)
		}
	})
}

// tokenSetup is a registry that asks for a Bearer token and a token address
// that gives one.
type tokenSetup struct {
	reg, tok *httptest.Server

	tokenStatus int // the token address's status; 200 gives the token
	finalStatus int // the registry's status for a request with the token

	mu        sync.Mutex
	tokenReqs []tokenReq
	manifests []manifestReq
}

type tokenReq struct {
	query    url.Values
	user     string
	password string
	hasAuth  bool
	auth     string
}

type manifestReq struct {
	method, path, auth, accept string
}

const goodToken = "good-token-1"

func newTokenSetup(t *testing.T) *tokenSetup {
	t.Helper()
	s := &tokenSetup{tokenStatus: 200, finalStatus: 200}
	s.tok = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pw, has := r.BasicAuth()
		s.mu.Lock()
		s.tokenReqs = append(s.tokenReqs, tokenReq{r.URL.Query(), user, pw, has, r.Header.Get("Authorization")})
		status := s.tokenStatus
		s.mu.Unlock()
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte(`{"token":"` + goodToken + `","expires_in":300}`))
	}))
	s.reg = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		s.mu.Lock()
		s.manifests = append(s.manifests, manifestReq{r.Method, r.URL.Path, auth, r.Header.Get("Accept")})
		final := s.finalStatus
		s.mu.Unlock()
		if auth != "Bearer "+goodToken || final == 401 {
			w.Header().Set("Www-Authenticate",
				`Bearer realm="`+s.tok.URL+`/token",service="registry.test",scope="repository:`+repoName+`:pull"`)
			w.WriteHeader(401)
			return
		}
		if final == 200 {
			w.Header().Set("Docker-Content-Digest", digestA)
		}
		w.WriteHeader(final)
	}))
	return s
}

func (s *tokenSetup) image() string { return hostOf(s.reg) + "/" + repoName + ":tag" }

// answer sets the two servers' statuses.
func (s *tokenSetup) answer(token, final int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokenStatus, s.finalStatus = token, final
}

func (s *tokenSetup) tokens() []tokenReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]tokenReq(nil), s.tokenReqs...)
}

func (s *tokenSetup) manifestReqs() []manifestReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]manifestReq(nil), s.manifests...)
}

// Criterion 2: the token request and the repeated request.
func TestAskRegistryToken(t *testing.T) {
	t.Parallel()
	a := newAsker(t)
	t.Run("anonymous", func(t *testing.T) {
		s := newTokenSetup(t)
		if got := a.answer(s.image()); got != "present "+digestA {
			t.Fatalf("answer %q; want present %s", got, digestA)
		}
		tokens, manifests := s.tokens(), s.manifestReqs()
		if len(tokens) != 1 {
			t.Fatalf("%d token requests; want 1", len(tokens))
		}
		q := tokens[0]
		if q.query.Get("service") != "registry.test" || q.query.Get("scope") != "repository:"+repoName+":pull" {
			t.Errorf("token request query %v; want service and scope of the challenge", q.query)
		}
		if q.hasAuth || q.auth != "" {
			t.Errorf("token request carries authorization %q; want none", q.auth)
		}
		if len(manifests) != 2 {
			t.Fatalf("%d requests to the registry; want 2", len(manifests))
		}
		if last := manifests[1]; last.auth != "Bearer "+goodToken {
			t.Errorf("repeated request carries %q; want the token", last.auth)
		}
		if first := manifests[0]; first.auth != "" {
			t.Errorf("first request carries %q; want no authorization", first.auth)
		}
		for _, m := range manifests {
			if m.path != "/v2/"+repoName+"/manifests/tag" {
				t.Errorf("request for %q; want the manifest of the tag", m.path)
			}
		}
	})
	t.Run("with credentials", func(t *testing.T) {
		// The password holds characters that need quoting in a configuration.
		for _, pw := range []string{"secret", `p"a\ss $x #y`, "it's=a;test"} {
			s := newTokenSetup(t)
			got := a.answer(s.image(), "REGISTRY_USER=someone", "REGISTRY_PASSWORD="+pw)
			if got != "present "+digestA {
				t.Fatalf("answer %q; want present %s", got, digestA)
			}
			q := s.tokens()[0]
			if !q.hasAuth || q.user != "someone" || q.password != pw {
				t.Errorf("token request basic authentication %q, %q (present %v); want someone and %q", q.user, q.password, q.hasAuth, pw)
			}
			if q.query.Get("service") != "registry.test" {
				t.Errorf("token request query %v lost the service", q.query)
			}
		}
	})
	t.Run("only one of the two is set", func(t *testing.T) {
		for _, env := range [][]string{{"REGISTRY_USER=someone"}, {"REGISTRY_PASSWORD=secret"}} {
			s := newTokenSetup(t)
			a.answer(s.image(), env...)
			if tokens := s.tokens(); len(tokens) != 1 || tokens[0].auth != "" {
				t.Errorf("with %v the token request was %+v; want one with no authorization", env, tokens)
			}
		}
	})
	t.Run("answers of the token address", func(t *testing.T) {
		for status, want := range map[int]string{
			401: "denied", 403: "denied", 404: "unknown", 429: "unknown", 500: "unknown", 503: "unknown",
		} {
			s := newTokenSetup(t)
			s.answer(status, 200)
			if got := a.answer(s.image()); got != want {
				t.Errorf("token address status %d: answer %q; want %s", status, got, want)
			}
		}
	})
	t.Run("token address cannot be reached", func(t *testing.T) {
		s := newTokenSetup(t)
		s.tok.Close()
		if got := a.answer(s.image()); got != "unknown" {
			t.Errorf("answer %q; want unknown", got)
		}
	})
	t.Run("answers of the registry after the token", func(t *testing.T) {
		for status, want := range map[int]string{
			200: "present " + digestA, 401: "denied", 403: "denied", 404: "absent",
			429: "unknown", 500: "unknown", 503: "unknown",
		} {
			s := newTokenSetup(t)
			s.answer(200, status)
			if got := a.answer(s.image()); got != want {
				t.Errorf("final status %d: answer %q; want %s", status, got, want)
			}
		}
	})
}

// Criterion 3: the scheme.
func TestAskRegistryScheme(t *testing.T) {
	t.Parallel()
	a := newAsker(t)
	t.Run("127.0.0.1 and localhost over http", func(t *testing.T) {
		srv := serveHandler(t, statusHandler(200, digestA))
		_, port, err := net.SplitHostPort(hostOf(srv))
		if err != nil {
			t.Fatal(err)
		}
		for _, host := range []string{"127.0.0.1:" + port, "localhost:" + port} {
			if got := a.answer(host + "/" + repoName + ":tag"); got != "present "+digestA {
				t.Errorf("%s: answer %q; want present %s", host, got, digestA)
			}
		}
	})
	t.Run("any other address over https", func(t *testing.T) {
		// 127.0.0.2 is on the loopback but is neither name the script takes
		// for plain http.
		secure := newTrustedTLS(t, "127.0.0.2")
		srv := secure.serve(t, statusHandler(200, digestA))
		got := a.answer(hostOf(srv)+"/"+repoName+":tag", secure.env...)
		if got != "present "+digestA {
			t.Errorf("answer %q; want present %s over https", got, digestA)
		}
	})
	t.Run("a plain http server at another address is not reached", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.2:0")
		if err != nil {
			t.Skipf("cannot listen on 127.0.0.2: %v", err)
		}
		var mu sync.Mutex
		called := false
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			called = true
			mu.Unlock()
			w.Header().Set("Docker-Content-Digest", digestA)
		}))
		_ = srv.Listener.Close()
		srv.Listener = ln
		srv.Start()
		t.Cleanup(srv.Close)
		got := a.answer(hostOf(srv) + "/" + repoName + ":tag")
		mu.Lock()
		defer mu.Unlock()
		if called || got != "unknown" {
			t.Errorf("answer %q, handler called %v; want unknown and not called", got, called)
		}
	})
}

// Criterion 3: the number of arguments.
func TestAskRegistryUsage(t *testing.T) {
	t.Parallel()
	a := newAsker(t)
	for _, args := range [][]string{
		nil,
		{"127.0.0.1:1/owner/nommie-backend:tag", "extra"},
		{"a", "b", "c"},
	} {
		if res := a.ask(args); res.code != 2 {
			t.Errorf("args %v: exit %d, stdout %q; want 2", args, res.code, res.stdout)
		}
	}
}

// trustedTLS serves over https on one loopback address, with a certificate that
// a script's curl trusts when given env.
type trustedTLS struct {
	ip   string
	cert tls.Certificate
	env  []string
}

func newTrustedTLS(t *testing.T, ip string) trustedTLS {
	t.Helper()
	cert, caPEM := selfSigned(t, net.ParseIP(ip))
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return trustedTLS{ip: ip, cert: cert, env: []string{"CURL_CA_BUNDLE=" + ca, "SSL_CERT_FILE=" + ca}}
}

func (tt trustedTLS) serve(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	ln, err := net.Listen("tcp", tt.ip+":0")
	if err != nil {
		t.Skipf("cannot listen on %s: %v", tt.ip, err)
	}
	srv := httptest.NewUnstartedServer(h)
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{tt.cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// tokenAddress gives goodToken to whoever asks, and records each request.
type tokenAddress struct {
	mu   sync.Mutex
	reqs []tokenReq
}

func (a *tokenAddress) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, pw, has := r.BasicAuth()
	a.mu.Lock()
	a.reqs = append(a.reqs, tokenReq{r.URL.Query(), user, pw, has, r.Header.Get("Authorization")})
	a.mu.Unlock()
	_, _ = w.Write([]byte(`{"token":"` + goodToken + `","expires_in":300}`))
}

func (a *tokenAddress) requests() []tokenReq {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]tokenReq(nil), a.reqs...)
}

// bearerFront asks for a token from realm before it lets a request through to
// inner, and counts the requests that reach it.
func bearerFront(realm string, asked *atomic.Int32, inner http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			w.Header().Set("Www-Authenticate",
				`Bearer realm="`+realm+`",service="registry.test",scope="repository:`+repoName+`:pull"`)
			w.WriteHeader(401)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

// refusedRealms are realms that are not https addresses, each made from the
// host and port of a token address that answers plain http.
var refusedRealms = []struct {
	name  string
	realm func(hostPort string) string
}{
	{"http", func(h string) string { return "http://" + h + "/token" }},
	{"http in capitals", func(h string) string { return "HTTP://" + h + "/token" }},
	{"no scheme", func(h string) string { return h + "/token" }},
}

var credentialSettings = []struct {
	name string
	env  []string
}{
	{"anonymous", nil},
	{"with credentials", []string{"REGISTRY_USER=someone", "REGISTRY_PASSWORD=secret"}},
}

// A registry asked over https cannot have the token, or the credentials, sent
// to an address that is not https.
func TestAskRegistryRefusesARealmThatIsNotHTTPS(t *testing.T) {
	t.Parallel()
	a := newAsker(t)
	for _, r := range refusedRealms {
		for _, c := range credentialSettings {
			t.Run(r.name+" "+c.name, func(t *testing.T) {
				secure := newTrustedTLS(t, "127.0.0.2")
				tok := &tokenAddress{}
				tokSrv := serveHandler(t, tok)
				var asked atomic.Int32
				reg := secure.serve(t, bearerFront(r.realm(hostOf(tokSrv)), &asked, statusHandler(200, digestA)))

				res := a.ask([]string{hostOf(reg) + "/" + repoName + ":tag"}, append(secure.env, c.env...)...)

				if asked.Load() == 0 {
					t.Fatalf("the registry was not asked; stderr %q", res.stderr)
				}
				if reqs := tok.requests(); len(reqs) != 0 {
					t.Errorf("the token address received %+v; want no request", reqs)
				}
				if res.code != 0 || res.stdout != "unknown\n" {
					t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and unknown", res.code, res.stdout, res.stderr)
				}
			})
		}
	}
}

// An https realm is asked and its token used, for a registry asked over https
// and for one at 127.0.0.1, asked over http.
func TestAskRegistryUsesAnHTTPSRealm(t *testing.T) {
	t.Parallel()
	a := newAsker(t)
	for _, overHTTPS := range []bool{true, false} {
		for _, c := range credentialSettings {
			t.Run(fmt.Sprintf("registry over https %v %s", overHTTPS, c.name), func(t *testing.T) {
				ip := "127.0.0.1"
				if overHTTPS {
					ip = "127.0.0.2"
				}
				secure := newTrustedTLS(t, ip)
				tok := &tokenAddress{}
				tokSrv := secure.serve(t, tok)
				var asked atomic.Int32
				front := bearerFront(tokSrv.URL+"/token", &asked, statusHandler(200, digestA))
				var reg *httptest.Server
				if overHTTPS {
					reg = secure.serve(t, front)
				} else {
					reg = serveHandler(t, front)
				}

				got := a.answer(hostOf(reg)+"/"+repoName+":tag", append(secure.env, c.env...)...)

				if got != "present "+digestA {
					t.Errorf("answer %q; want present %s", got, digestA)
				}
				reqs := tok.requests()
				if len(reqs) != 1 {
					t.Fatalf("%d token requests; want 1", len(reqs))
				}
				if q := reqs[0]; c.env == nil && q.auth != "" {
					t.Errorf("anonymous token request carries authorization %q", q.auth)
				} else if c.env != nil && (q.user != "someone" || q.password != "secret") {
					t.Errorf("token request basic authentication %q, %q; want the credentials", q.user, q.password)
				}
			})
		}
	}
}

// selfSigned makes a certificate for an IP address, which also serves as the
// authority that signed it.
func selfSigned(t *testing.T, ip net.IP) (tls.Certificate, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "registry.test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{ip},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return cert, certPEM
}
