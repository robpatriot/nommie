// Package config reads the server's settings from the environment (D-44). It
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
)

// The environment variables that hold the settings.
const (
	DatabaseURLVar = "DATABASE_URL"
	ListenAddrVar  = "LISTEN_ADDR"
)

// Config holds every setting of the server. A Config from Load is valid.
type Config struct {
	// DatabaseURL is the complete URL of the database. It holds a password:
	// never log it.
	DatabaseURL string
	// ListenAddr is the host and port the server listens on. The host may be
	// empty, for every address of the machine.
	ListenAddr string
}

// Load reads and checks every setting. Its error names each setting that is
// missing or malformed, not only the first, and never repeats a value: a
// setting may hold a secret.
func Load() (Config, error) {
	cfg := Config{
		DatabaseURL: os.Getenv(DatabaseURLVar),
		ListenAddr:  os.Getenv(ListenAddrVar),
	}
	if err := errors.Join(
		check(DatabaseURLVar, cfg.DatabaseURL, validDatabaseURL),
		check(ListenAddrVar, cfg.ListenAddr, validListenAddr),
	); err != nil {
		return Config{}, err
	}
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
