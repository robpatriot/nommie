package config_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/config"
)

// validURL holds no password: it belongs in the file DATABASE_PASSWORD_FILE
// names.
const validURL = "postgres://nommie@localhost:5432/nommie?sslmode=disable"

// dbPassword is the password setDatabase puts in the file.
const dbPassword = "db-pass-contents-0042"

// writeCredential writes content to a new file and returns its path.
func writeCredential(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// setDatabase gives DATABASE_URL and DATABASE_PASSWORD_FILE valid values.
func setDatabase(t *testing.T) {
	t.Helper()
	set(t, config.DatabaseURLVar, validURL)
	set(t, config.DatabasePasswordFileVar, writeCredential(t, dbPassword+"\n"))
}

// set gives a setting a value for the test; an empty value unsets it.
func set(t *testing.T, name, value string) {
	t.Helper()
	t.Setenv(name, value) // registers the restore of the original value
	if value == "" {
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadValid(t *testing.T) {
	for _, addr := range []string{":8080", "localhost:8080", "0.0.0.0:80", "[::1]:9000"} {
		t.Run(addr, func(t *testing.T) {
			setSignIn(t)
			setDatabase(t)
			set(t, config.ListenAddrVar, addr)
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			want := "postgres://nommie:" + dbPassword + "@localhost:5432/nommie?sslmode=disable"
			if _, err := url.Parse(cfg.DatabaseURL); err != nil || cfg.DatabaseURL != want {
				t.Errorf("DatabaseURL does not carry the password from the file at the same server, database and query")
			}
			if cfg.ListenAddr != addr {
				t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, addr)
			}
		})
	}
}

func TestLoadRefusesEachSetting(t *testing.T) {
	const secret = "s3cr3t-pw"
	cases := []struct {
		name       string
		url, addr  string
		wantNamed  []string
		wantAbsent []string
	}{
		{"url missing", "", ":8080", []string{config.DatabaseURLVar}, []string{config.ListenAddrVar}},
		{"addr missing", validURL, "", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"both missing", "", "", []string{config.DatabaseURLVar, config.ListenAddrVar}, nil},
		{"url malformed", "postgres://u:" + secret + "@localhost:notaport/db", ":8080", []string{config.DatabaseURLVar}, []string{config.ListenAddrVar}},
		{"addr without port", validURL, "localhost", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"addr bare port", validURL, "8080", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"addr port not a number", validURL, "localhost:abc", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"addr port too large", validURL, "localhost:99999", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"addr empty port", validURL, "localhost:", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"addr colon only", validURL, ":", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"addr port zero", validURL, "localhost:0", []string{config.ListenAddrVar}, []string{config.DatabaseURLVar}},
		{"url keyword form", "host=localhost dbname=nommie", ":8080", []string{config.DatabaseURLVar}, []string{config.ListenAddrVar}},
		{"url other scheme", "mysql://u:" + secret + "@localhost/db", ":8080", []string{config.DatabaseURLVar}, []string{config.ListenAddrVar}},
		{"url without host", "postgres:///nommie", ":8080", []string{config.DatabaseURLVar}, []string{config.ListenAddrVar}},
		{"url without database", "postgres://u:" + secret + "@localhost:5432", ":8080", []string{config.DatabaseURLVar}, []string{config.ListenAddrVar}},
		{"url scheme only", "postgres://", ":8080", []string{config.DatabaseURLVar}, []string{config.ListenAddrVar}},
		{"both malformed", "postgres://u:" + secret + "@localhost:notaport/db", "nonsense", []string{config.DatabaseURLVar, config.ListenAddrVar}, nil},
		{"url malformed, addr missing", "postgres://u:" + secret + "@localhost:notaport/db", "", []string{config.DatabaseURLVar, config.ListenAddrVar}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setSignIn(t)
			setDatabase(t)
			set(t, config.DatabaseURLVar, tc.url)
			set(t, config.ListenAddrVar, tc.addr)
			cfg, err := config.Load()
			if err == nil {
				t.Fatalf("Load = %+v, want an error", cfg)
			}
			msg := err.Error()
			for _, name := range tc.wantNamed {
				if !strings.Contains(msg, name) {
					t.Errorf("error does not name %s: %q", name, msg)
				}
			}
			for _, name := range tc.wantAbsent {
				if strings.Contains(msg, name) {
					t.Errorf("error names %s, which is fine: %q", name, msg)
				}
			}
			for _, value := range []string{secret, tc.addr, tc.url, dbPassword} {
				if value != "" && strings.Contains(msg, value) {
					t.Errorf("error repeats a value %q: %q", value, msg)
				}
			}
		})
	}
}
