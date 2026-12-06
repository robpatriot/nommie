// Package config reads the server's settings from the environment. It
// is the only code that reads the environment: everything else receives its
// settings as values.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// The environment variables that hold the settings.
const (
	DatabaseURLVar = "DATABASE_URL"
	ListenAddrVar  = "LISTEN_ADDR"
	PublicURLVar   = "PUBLIC_URL"
	IssuerURLVar   = "OIDC_ISSUER_URL"
	ClientIDVar    = "GOOGLE_CLIENT_ID"
	// ClientSecretVar holds a secret: never log its value.
	ClientSecretVar   = "GOOGLE_CLIENT_SECRET"
	AllowedEmailsVar  = "ALLOWED_EMAILS"
	AdminEmailVar     = "ADMIN_EMAIL"
	TrustedProxiesVar = "TRUSTED_PROXIES"
)

// Config holds every setting of the server. A Config from Load is valid.
type Config struct {
	// DatabaseURL is the complete URL of the database. It holds a password:
	// never log it.
	DatabaseURL string
	// ListenAddr is the host and port the server listens on. The host may be
	// empty, for every address of the machine.
	ListenAddr string
	// PublicURL is the origin people reach the site at, in the form a
	// browser writes one: a lower-case scheme and host, a port only when it
	// is not the scheme's own, and nothing after. It is https unless the
	// host is this machine.
	PublicURL string
	// IssuerURL is the OpenID Connect issuer that signs people in:
	// Google in production. It is https unless PublicURL is on this machine,
	// so that a deployed server cannot be pointed at the fake provider of
	// development.
	IssuerURL string
	// ClientID and ClientSecret are the site's credentials at the issuer.
	ClientID     string
	ClientSecret string
	// Allowlist says who may create an account. Unset, it is open.
	Allowlist auth.Allowlist
	// AdminEmail is the bootstrap admin's email, normalized, or empty when
	// there is none.
	AdminEmail string
	// TrustedProxies says which proxies are believed about the address a
	// request came from. Unset, none is.
	TrustedProxies ratelimit.Proxies
}

// Load reads and checks every setting. Its error names each setting that is
// missing or malformed, not only the first, and never repeats a value: a
// setting may hold a secret.
func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:  os.Getenv(DatabaseURLVar),
		ListenAddr:   os.Getenv(ListenAddrVar),
		PublicURL:    os.Getenv(PublicURLVar),
		IssuerURL:    os.Getenv(IssuerURLVar),
		ClientID:     os.Getenv(ClientIDVar),
		ClientSecret: os.Getenv(ClientSecretVar),
		AdminEmail:   auth.NormalizeEmail(os.Getenv(AdminEmailVar)),
	}
	origin, originOK := canonicalOrigin(cfg.PublicURL)
	local := originOK && onThisMachine(origin)
	allowlist, allowlistErr := auth.ParseAllowlist(os.Getenv(AllowedEmailsVar))
	if allowlistErr != nil {
		allowlistErr = fmt.Errorf("%s is malformed: %w", AllowedEmailsVar, allowlistErr)
	}
	cfg.Allowlist = allowlist
	proxies, proxiesErr := ratelimit.ParseProxies(os.Getenv(TrustedProxiesVar))
	if proxiesErr != nil {
		proxiesErr = fmt.Errorf("%s is malformed: %w", TrustedProxiesVar, proxiesErr)
	}
	cfg.TrustedProxies = proxies

	var adminErr error
	if cfg.AdminEmail != "" && !auth.ValidEmail(cfg.AdminEmail) {
		adminErr = fmt.Errorf("%s is malformed", AdminEmailVar)
	}
	if err := errors.Join(
		check(DatabaseURLVar, cfg.DatabaseURL, validDatabaseURL),
		check(ListenAddrVar, cfg.ListenAddr, validListenAddr),
		check(PublicURLVar, cfg.PublicURL, func(string) bool { return originOK }),
		check(IssuerURLVar, cfg.IssuerURL, func(v string) bool { return validIssuerURL(v, local) }),
		check(ClientIDVar, cfg.ClientID, notBlank),
		check(ClientSecretVar, cfg.ClientSecret, notBlank),
		allowlistErr,
		adminErr,
		proxiesErr,
	); err != nil {
		return Config{}, err
	}
	cfg.PublicURL = origin
	return cfg, nil
}

// check reports a setting that is unset, empty or refused by valid.
func check(name, value string, valid func(string) bool) error {
	switch {
	case value == "":
		return fmt.Errorf("%s is not set", name)
	case !valid(value):
		return fmt.Errorf("%s is malformed", name)
	}
	return nil
}

// validDatabaseURL accepts only a complete URL: one that names its host and
// its database. The driver would accept less and fill the gaps from its own
// environment variables, which would be settings read outside this package.
func validDatabaseURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return false
	}
	if u.Hostname() == "" || strings.Trim(u.Path, "/") == "" {
		return false
	}
	_, err = pgxpool.ParseConfig(value)
	return err == nil
}

func validListenAddr(value string) bool {
	_, port, err := net.SplitHostPort(value)
	if err != nil {
		return false
	}
	// Port 0 asks the system for any free port, which nothing could then
	// find; an empty port resolves to it.
	number, err := net.LookupPort("tcp", port)
	return err == nil && number != 0
}

// canonicalOrigin returns an origin in the form a browser writes one, and
// whether the value is an origin at all: a scheme and a host with at most a
// trailing slash after them. The canonical form matters: it is compared
// with the Origin header a browser sends, and its scheme decides whether
// cookies are marked for encrypted connections only. Plain http is accepted
// only for this machine.
func canonicalOrigin(value string) (string, bool) {
	u, ok := parseHTTPURL(value)
	if !ok || (u.Path != "" && u.Path != "/") || strings.ContainsAny(value, "?#") {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	origin := u.Scheme + "://" + host
	return origin, u.Scheme == "https" || onThisMachine(origin)
}

// validIssuerURL accepts an https URL, and a plain http one only when the
// site itself is served from this machine.
func validIssuerURL(value string, local bool) bool {
	u, ok := parseHTTPURL(value)
	if !ok || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || local
}

// parseHTTPURL parses an http or https URL that names a host and carries no
// user.
func parseHTTPURL(value string) (*url.URL, bool) {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return nil, false
	}
	return u, u.Scheme == "http" || u.Scheme == "https"
}

// onThisMachine reports whether a URL's host is localhost or a loopback
// address.
func onThisMachine(value string) bool {
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func notBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}
