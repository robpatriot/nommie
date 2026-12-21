// Package config reads the settings of the server and of the migration step
// from the environment. It is the only code that reads the environment:
// everything else receives its settings as values.
//
// A credential is never a setting's value. The setting names a file that
// holds it, so that in a stack it can be a secret that no inspection of the
// container shows.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// The environment variables that hold the settings.
const (
	// DatabaseURLVar names the server, the database and the restricted role
	// the backend connects as. It holds no password.
	DatabaseURLVar          = "DATABASE_URL"
	DatabasePasswordFileVar = "DATABASE_PASSWORD_FILE"
	// DatabaseOwnerVar and DatabaseOwnerPasswordFileVar are the migration
	// step's alone: the role that owns the schema.
	DatabaseOwnerVar             = "DATABASE_OWNER"
	DatabaseOwnerPasswordFileVar = "DATABASE_OWNER_PASSWORD_FILE"
	ListenAddrVar                = "LISTEN_ADDR"
	PublicURLVar                 = "PUBLIC_URL"
	IssuerURLVar                 = "OIDC_ISSUER_URL"
	ClientIDVar                  = "GOOGLE_CLIENT_ID"
	ClientSecretFileVar          = "GOOGLE_CLIENT_SECRET_FILE"
	AllowedEmailsVar             = "ALLOWED_EMAILS"
	AdminEmailVar                = "ADMIN_EMAIL"
	TrustedProxiesVar            = "TRUSTED_PROXIES"
	SignInBurstVar               = "SIGN_IN_BURST"
)

// Config holds every setting of the server. A Config from Load is valid.
type Config struct {
	// DatabaseURL is the complete URL of the database, the restricted role's
	// password included: never log it.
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
	// SignInBurst is the burst of the sign-in limit: how many requests one
	// address may make to the sign-in endpoints at once. Zero means the
	// default burst of api.DefaultLimits.
	SignInBurst int
}

// Load reads and checks every setting. Its error names each setting that is
// missing or malformed, not only the first, and never repeats a value: a
// setting may hold a secret.
func Load() (Config, error) {
	db, dbErr := loadDatabase()
	clientSecret, secretErr := readCredential(ClientSecretFileVar)
	cfg := Config{
		ListenAddr:   os.Getenv(ListenAddrVar),
		PublicURL:    os.Getenv(PublicURLVar),
		IssuerURL:    os.Getenv(IssuerURLVar),
		ClientID:     os.Getenv(ClientIDVar),
		ClientSecret: clientSecret,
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
	burst, burstErr := loadSignInBurst()
	cfg.SignInBurst = burst

	var adminErr error
	if cfg.AdminEmail != "" && !auth.ValidEmail(cfg.AdminEmail) {
		adminErr = fmt.Errorf("%s is malformed", AdminEmailVar)
	}
	if err := errors.Join(
		dbErr,
		check(ListenAddrVar, cfg.ListenAddr, validListenAddr),
		check(PublicURLVar, cfg.PublicURL, func(string) bool { return originOK }),
		check(IssuerURLVar, cfg.IssuerURL, func(v string) bool { return validIssuerURL(v, local) }),
		check(ClientIDVar, cfg.ClientID, notBlank),
		secretErr,
		allowlistErr,
		adminErr,
		proxiesErr,
		burstErr,
	); err != nil {
		return Config{}, err
	}
	cfg.DatabaseURL = db.url.String()
	cfg.PublicURL = origin
	return cfg, nil
}

// loadSignInBurst reads SIGN_IN_BURST. Unset or empty means the default, zero.
// Otherwise it must be a whole number of 1 or more in decimal digits alone:
// a sign, a space or a fraction is refused, as is a number too large for an
// int, so that a typo does not quietly leave the default in force.
func loadSignInBurst() (int, error) {
	value := os.Getenv(SignInBurstVar)
	if value == "" {
		return 0, nil
	}
	malformed := fmt.Errorf("%s is malformed", SignInBurstVar)
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, malformed
		}
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return 0, malformed
	}
	return n, nil
}

// Migration holds the settings of the migration step. It connects as the
// owner of the schema, and gives the restricted role the backend connects as
// its password and its rights.
type Migration struct {
	// OwnerURL is the complete URL of the database for the owner, its
	// password included: never log it.
	OwnerURL string
	// Role is the restricted role, from DATABASE_URL.
	Role string
	// RolePassword is the restricted role's password: never log it.
	RolePassword string
}

// LoadMigration reads and checks the migration step's settings, by the same
// rules as Load. The owner's URL is DATABASE_URL with the owner's name and
// password in place of the restricted role's, so the server and the
// database are each written once.
func LoadMigration() (Migration, error) {
	db, dbErr := loadDatabase()
	owner := os.Getenv(DatabaseOwnerVar)
	ownerPassword, ownerPasswordErr := readCredential(DatabaseOwnerPasswordFileVar)
	ownerErr := check(DatabaseOwnerVar, owner, notBlank)
	if ownerErr == nil && dbErr == nil && owner == db.role {
		ownerErr = fmt.Errorf("%s names the same role as %s", DatabaseOwnerVar, DatabaseURLVar)
	}
	if err := errors.Join(dbErr, ownerErr, ownerPasswordErr); err != nil {
		return Migration{}, err
	}
	ownerURL := *db.url
	ownerURL.User = url.UserPassword(owner, ownerPassword)
	return Migration{OwnerURL: ownerURL.String(), Role: db.role, RolePassword: db.password}, nil
}

// database is DATABASE_URL completed with the password from
// DATABASE_PASSWORD_FILE.
type database struct {
	url      *url.URL // holds the password
	role     string
	password string
}

// loadDatabase reads DATABASE_URL and DATABASE_PASSWORD_FILE. The URL must
// name its role and hold no password: the password has one place, the file,
// which the backend and the migration step share.
func loadDatabase() (database, error) {
	raw := os.Getenv(DatabaseURLVar)
	password, passwordErr := readCredential(DatabasePasswordFileVar)
	var urlErr error
	u, ok := parseDatabaseURL(raw)
	switch {
	case raw == "":
		urlErr = fmt.Errorf("%s is not set", DatabaseURLVar)
	case !ok:
		urlErr = fmt.Errorf("%s is malformed", DatabaseURLVar)
	case u.User == nil || u.User.Username() == "":
		urlErr = fmt.Errorf("%s names no user", DatabaseURLVar)
	case hasPassword(u):
		urlErr = fmt.Errorf("%s holds a password: it belongs in the file %s names", DatabaseURLVar, DatabasePasswordFileVar)
	case hasQuery(u, "user"):
		// The driver would connect as that user, not the one the
		// migration step grants rights to.
		urlErr = fmt.Errorf("%s names its user in the query: it belongs before the @", DatabaseURLVar)
	}
	if err := errors.Join(urlErr, passwordErr); err != nil {
		return database{}, err
	}
	role := u.User.Username()
	u.User = url.UserPassword(role, password)
	return database{url: u, role: role, password: password}, nil
}

func hasPassword(u *url.URL) bool {
	_, set := u.User.Password()
	return set || hasQuery(u, "password")
}

// hasQuery reports whether the URL's query sets the parameter.
func hasQuery(u *url.URL, name string) bool {
	for key := range u.Query() {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// readCredential reads the credential in the file that the variable name
// names. Line breaks at the end are removed, since an editor or echo adds
// one; nothing else is, since anything else may be part of the credential.
// The error names the variable but repeats neither its value, a path that
// may say more than it should, nor anything read.
func readCredential(name string) (string, error) {
	path := os.Getenv(name)
	if path == "" {
		return "", fmt.Errorf("%s is not set", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s names a file that cannot be read", name)
	}
	value := strings.TrimRight(string(data), "\r\n")
	if !notBlank(value) {
		return "", fmt.Errorf("%s names a file that holds no credential", name)
	}
	return value, nil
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

// parseDatabaseURL accepts only a complete URL: one that names its host and
// its database. The driver would accept less and fill the gaps from its own
// environment variables, which would be settings read outside this package.
func parseDatabaseURL(value string) (*url.URL, bool) {
	u, err := url.Parse(value)
	if err != nil {
		return nil, false
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return nil, false
	}
	if u.Hostname() == "" || strings.Trim(u.Path, "/") == "" {
		return nil, false
	}
	if _, err := pgxpool.ParseConfig(value); err != nil {
		return nil, false
	}
	return u, true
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
