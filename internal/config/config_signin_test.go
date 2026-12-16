package config_test

import (
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/config"
)

// setSignIn gives every setting the server needs apart from the database and
// the listen address a valid value, and leaves the optional ones unset.
func setSignIn(t *testing.T) {
	t.Helper()
	set(t, config.PublicURLVar, "https://nommie.example")
	set(t, config.IssuerURLVar, "https://accounts.example.test")
	set(t, config.ClientIDVar, "client-id-value")
	set(t, config.ClientSecretFileVar, writeCredential(t, "client-secret-value\n"))
	set(t, config.AllowedEmailsVar, "")
	set(t, config.AdminEmailVar, "")
}

func setBase(t *testing.T) {
	t.Helper()
	setDatabase(t)
	set(t, config.ListenAddrVar, ":8080")
	setSignIn(t)
}

func TestLoadSignInSettings(t *testing.T) {
	setBase(t)
	set(t, config.AllowedEmailsVar, "alice@example.test, *@corp.test")
	set(t, config.AdminEmailVar, "  Admin@Example.TEST ")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.PublicURL != "https://nommie.example" {
		t.Errorf("PublicURL = %q", cfg.PublicURL)
	}
	if cfg.IssuerURL != "https://accounts.example.test" {
		t.Errorf("IssuerURL = %q", cfg.IssuerURL)
	}
	if cfg.ClientID != "client-id-value" {
		t.Errorf("ClientID = %q", cfg.ClientID)
	}
	if cfg.ClientSecret != "client-secret-value" {
		t.Errorf("ClientSecret = %q", cfg.ClientSecret)
	}
	if cfg.AdminEmail != "admin@example.test" {
		t.Errorf("AdminEmail = %q, want it normalized", cfg.AdminEmail)
	}
	if cfg.Allowlist.Open() {
		t.Error("the allowlist is open though ALLOWED_EMAILS is set")
	}
	for email, want := range map[string]bool{
		"alice@example.test": true,
		"bob@corp.test":      true,
		"bob@example.test":   false,
	} {
		if got := cfg.Allowlist.Allows(email); got != want {
			t.Errorf("Allows(%q) = %v, want %v", email, got, want)
		}
	}
}

func TestLoadOptionalSettingsUnset(t *testing.T) {
	setBase(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Allowlist.Open() {
		t.Error("the allowlist is not open though ALLOWED_EMAILS is unset")
	}
	if cfg.AdminEmail != "" {
		t.Errorf("AdminEmail = %q, want none", cfg.AdminEmail)
	}
}

func TestLoadBlankAllowlistIsOpen(t *testing.T) {
	setBase(t)
	t.Setenv(config.AllowedEmailsVar, "   ")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Allowlist.Open() {
		t.Error("a blank ALLOWED_EMAILS gives a list that is not open")
	}
}

func TestLoadOnThisMachine(t *testing.T) {
	cases := []struct{ name, public, issuer string }{
		{"localhost, plain http issuer", "http://localhost:5173", "http://localhost:9000"},
		{"loopback address", "http://127.0.0.1:8080", "http://127.0.0.1:9000"},
		{"loopback IPv6", "http://[::1]:8080", "http://[::1]:9000"},
		{"localhost with https issuer", "http://localhost:5173", "https://accounts.example.test"},
		{"https on localhost", "https://localhost:8443", "http://localhost:9000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setBase(t)
			set(t, config.PublicURLVar, tc.public)
			set(t, config.IssuerURLVar, tc.issuer)
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.PublicURL != tc.public || cfg.IssuerURL != tc.issuer {
				t.Errorf("PublicURL, IssuerURL = %q, %q, want %q, %q", cfg.PublicURL, cfg.IssuerURL, tc.public, tc.issuer)
			}
		})
	}
}

func TestLoadWritesThePublicURLAsABrowserWritesAnOrigin(t *testing.T) {
	cases := []struct{ name, set, want string }{
		{"as written", "https://nommie.example", "https://nommie.example"},
		{"upper case scheme and host", "HTTPS://Nommie.EXAMPLE", "https://nommie.example"},
		{"trailing slash", "https://nommie.example/", "https://nommie.example"},
		{"default https port", "https://nommie.example:443", "https://nommie.example"},
		{"default https port, upper case", "HTTPS://NOMMIE.EXAMPLE:443", "https://nommie.example"},
		{"other port kept", "https://nommie.example:8443", "https://nommie.example:8443"},
		{"port 80 on https kept", "https://nommie.example:80", "https://nommie.example:80"},
		{"default http port", "http://localhost:80", "http://localhost"},
		{"port 443 on http kept", "http://localhost:443", "http://localhost:443"},
		{"http port kept", "http://localhost:5173", "http://localhost:5173"},
		{"upper case localhost", "HTTP://LOCALHOST:5173", "http://localhost:5173"},
		{"IPv6 loopback", "http://[::1]:8080", "http://[::1]:8080"},
		{"IPv6 loopback, default port", "http://[::1]:80", "http://[::1]"},
		{"IPv6 loopback, no port", "http://[::1]", "http://[::1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setBase(t)
			set(t, config.PublicURLVar, tc.set)
			set(t, config.IssuerURLVar, "https://accounts.example.test")
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.PublicURL != tc.want {
				t.Errorf("PublicURL = %q, want %q", cfg.PublicURL, tc.want)
			}
		})
	}
}

func TestLoadUpperCaseLocalhostCountsAsThisMachine(t *testing.T) {
	setBase(t)
	set(t, config.PublicURLVar, "HTTP://LOCALHOST:5173")
	set(t, config.IssuerURLVar, "http://localhost:9000")
	if _, err := config.Load(); err != nil {
		t.Errorf("Load: %v", err)
	}
}

func TestLoadRefusesSignInSettings(t *testing.T) {
	const secret = "never-repeat-this-secret"
	cases := []struct {
		name      string
		set       map[string]string
		wantNamed []string
	}{
		{"public url missing", map[string]string{config.PublicURLVar: ""}, []string{config.PublicURLVar}},
		{"public url without scheme", map[string]string{config.PublicURLVar: "nommie.example"}, []string{config.PublicURLVar}},
		{"public url plain http off this machine", map[string]string{config.PublicURLVar: "http://nommie.example"}, []string{config.PublicURLVar}},
		{"public url with a path", map[string]string{config.PublicURLVar: "https://nommie.example/app"}, []string{config.PublicURLVar}},
		{"public url with a query", map[string]string{config.PublicURLVar: "https://nommie.example?x=1"}, []string{config.PublicURLVar}},
		{"public url with an empty query", map[string]string{config.PublicURLVar: "https://nommie.example?"}, []string{config.PublicURLVar}},
		{"public url with a fragment", map[string]string{config.PublicURLVar: "https://nommie.example#top"}, []string{config.PublicURLVar}},
		{"public url with an empty fragment", map[string]string{config.PublicURLVar: "https://nommie.example#"}, []string{config.PublicURLVar}},
		{"public url with a slash and an empty query", map[string]string{config.PublicURLVar: "https://nommie.example/?"}, []string{config.PublicURLVar}},
		{"public url with a slash and an empty fragment", map[string]string{config.PublicURLVar: "https://nommie.example/#"}, []string{config.PublicURLVar}},
		{"public url other scheme", map[string]string{config.PublicURLVar: "ftp://nommie.example"}, []string{config.PublicURLVar}},
		{"issuer missing", map[string]string{config.IssuerURLVar: ""}, []string{config.IssuerURLVar}},
		{"issuer plain http for a public site", map[string]string{config.IssuerURLVar: "http://accounts.example.test"}, []string{config.IssuerURLVar}},
		{"issuer plain http on this machine for a public site", map[string]string{config.IssuerURLVar: "http://localhost:9000"}, []string{config.IssuerURLVar}},
		{"issuer without scheme", map[string]string{config.IssuerURLVar: "accounts.example.test"}, []string{config.IssuerURLVar}},
		{"issuer other scheme", map[string]string{config.IssuerURLVar: "ftp://accounts.example.test"}, []string{config.IssuerURLVar}},
		{"client id missing", map[string]string{config.ClientIDVar: ""}, []string{config.ClientIDVar}},
		{"client secret file unset", map[string]string{config.ClientSecretFileVar: ""}, []string{config.ClientSecretFileVar}},
		{"allowlist entry without at sign", map[string]string{config.AllowedEmailsVar: "ok@example.test,hidden-entry-" + secret}, []string{config.AllowedEmailsVar}},
		{"allowlist empty entry", map[string]string{config.AllowedEmailsVar: "ok@example.test,,other@example.test"}, []string{config.AllowedEmailsVar}},
		{"allowlist trailing comma", map[string]string{config.AllowedEmailsVar: "ok@example.test,"}, []string{config.AllowedEmailsVar}},
		{"allowlist wildcard without domain", map[string]string{config.AllowedEmailsVar: "*@"}, []string{config.AllowedEmailsVar}},
		{"admin email without at sign", map[string]string{config.AdminEmailVar: "admin-" + secret}, []string{config.AdminEmailVar}},
		{"admin email wildcard", map[string]string{config.AdminEmailVar: "*@example.test"}, []string{config.AdminEmailVar}},
		{"admin email two at signs", map[string]string{config.AdminEmailVar: "a@@example.test"}, []string{config.AdminEmailVar}},
		{
			"several at once",
			map[string]string{
				config.PublicURLVar:        "http://nommie.example/" + secret,
				config.ClientIDVar:         "",
				config.ClientSecretFileVar: "",
				config.AllowedEmailsVar:    "no-at-sign-" + secret,
				config.AdminEmailVar:       "also-no-at-sign-" + secret,
			},
			[]string{config.PublicURLVar, config.ClientIDVar, config.ClientSecretFileVar, config.AllowedEmailsVar, config.AdminEmailVar},
		},
	}
	signInVars := []string{
		config.PublicURLVar, config.IssuerURLVar, config.ClientIDVar,
		config.ClientSecretFileVar, config.AllowedEmailsVar, config.AdminEmailVar,
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setBase(t)
			for name, value := range tc.set {
				set(t, name, value)
			}
			cfg, err := config.Load()
			if err == nil {
				t.Fatalf("Load = %+v, want an error", cfg)
			}
			msg := err.Error()
			named := map[string]bool{}
			for _, name := range tc.wantNamed {
				named[name] = true
				if !strings.Contains(msg, name) {
					t.Errorf("error does not name %s: %q", name, msg)
				}
			}
			for _, name := range signInVars {
				if !named[name] && strings.Contains(msg, name) {
					t.Errorf("error names %s, which is fine: %q", name, msg)
				}
			}
			for _, name := range []string{config.DatabaseURLVar, config.ListenAddrVar} {
				if strings.Contains(msg, name) {
					t.Errorf("error names %s, which is fine: %q", name, msg)
				}
			}
			for name, value := range tc.set {
				if value != "" && strings.Contains(msg, value) {
					t.Errorf("error repeats the value of %s: %q", name, msg)
				}
			}
			if strings.Contains(msg, secret) {
				t.Errorf("error repeats part of a value: %q", msg)
			}
		})
	}
}

// The settings that are valid are never repeated either, whatever else is
// wrong.
func TestLoadErrorNeverRepeatsAValue(t *testing.T) {
	setBase(t)
	set(t, config.ListenAddrVar, "nonsense")
	set(t, config.AdminEmailVar, "admin@example.test")
	_, err := config.Load()
	if err == nil {
		t.Fatal("Load succeeded")
	}
	for _, value := range []string{
		"https://nommie.example", "https://accounts.example.test", "client-id-value",
		"client-secret-value", "admin@example.test", validURL, dbPassword, "nonsense",
	} {
		if strings.Contains(err.Error(), value) {
			t.Errorf("error repeats %q: %q", value, err)
		}
	}
}
