package config_test

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/config"
)

// The files that hold credentials are made in a temporary folder: the rules
// under test are about files, so no test of them can avoid one.

// assertURL checks the user, password, host, port, database and query
// parameters of a database URL.
func assertURL(t *testing.T, raw, user, password, host, port, database string, query url.Values) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("the URL does not parse: %v", err)
	}
	if got := u.User.Username(); got != user {
		t.Errorf("user = %q, want %q", got, user)
	}
	if got, _ := u.User.Password(); got != password {
		t.Errorf("password = %q, want %q", got, password)
	}
	if u.Hostname() != host || u.Port() != port {
		t.Errorf("host and port = %q, %q, want %q, %q", u.Hostname(), u.Port(), host, port)
	}
	if got := strings.TrimPrefix(u.Path, "/"); got != database {
		t.Errorf("database = %q, want %q", got, database)
	}
	if !reflect.DeepEqual(u.Query(), query) {
		t.Errorf("query = %v, want %v", u.Query(), query)
	}
}

// Criterion 1.
func TestLoadPutsThePasswordFromTheFileIntoTheDatabaseURL(t *testing.T) {
	setBase(t)
	set(t, config.DatabaseURLVar, "postgres://app@host:5432/db?sslmode=disable&application_name=nommie")
	set(t, config.DatabasePasswordFileVar, writeCredential(t, "p@ss/word\n"))
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	assertURL(t, cfg.DatabaseURL, "app", "p@ss/word", "host", "5432", "db",
		url.Values{"sslmode": {"disable"}, "application_name": {"nommie"}})
}

// Criterion 2.
func TestLoadReadsTheClientSecretFileAndTrimsOnlyLineBreaks(t *testing.T) {
	cases := []struct{ name, content, want string }{
		{"as written", "s3cret", "s3cret"},
		{"one newline", "s3cret\n", "s3cret"},
		{"many newlines", "s3cret\n\n\n\n", "s3cret"},
		{"carriage returns", "s3cret\r\n\r\n", "s3cret"},
		{"spaces kept", " s3 cret \n", " s3 cret "},
		{"trailing tab kept", "s3cret\t\n", "s3cret\t"},
		{"leading newline kept", "\ns3cret\n", "\ns3cret"},
		{"inner newline kept", "s3\ncret\n", "s3\ncret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setBase(t)
			set(t, config.ClientSecretFileVar, writeCredential(t, tc.content))
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.ClientSecret != tc.want {
				t.Errorf("ClientSecret = %q, want %q", cfg.ClientSecret, tc.want)
			}
		})
	}
}

func TestLoadTrimsLineBreaksOfThePasswordFile(t *testing.T) {
	setBase(t)
	set(t, config.DatabasePasswordFileVar, writeCredential(t, "pw \n\n\n"))
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	assertURL(t, cfg.DatabaseURL, "nommie", "pw ", "localhost", "5432", "nommie", url.Values{"sslmode": {"disable"}})
}

// faultyFile names a way a credential file can be unusable, and makes the
// variable point to one.
type faultyFile struct {
	name string
	// make returns the value for the variable, and the content that the error
	// must not repeat.
	make func(t *testing.T) (value, contents string)
}

func faultyFiles() []faultyFile {
	return []faultyFile{
		{"missing", func(t *testing.T) (string, string) {
			return filepath.Join(t.TempDir(), "no-such-file"), ""
		}},
		{"a folder", func(t *testing.T) (string, string) {
			return t.TempDir(), ""
		}},
		{"unreadable", func(t *testing.T) (string, string) {
			const contents = "hidden-contents-77"
			path := writeCredential(t, contents)
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
			if f, err := os.Open(path); err == nil {
				_ = f.Close()
				t.Skip("this user can read a file with no permissions")
			}
			return path, contents
		}},
		{"empty", func(t *testing.T) (string, string) {
			return writeCredential(t, ""), ""
		}},
		{"only a newline", func(t *testing.T) (string, string) {
			return writeCredential(t, "\n"), ""
		}},
		{"only white space", func(t *testing.T) (string, string) {
			return writeCredential(t, " \t \r\n  \n"), ""
		}},
		{"unset", func(t *testing.T) (string, string) {
			return "", ""
		}},
	}
}

func assertNames(t *testing.T, err error, named []string, absent []string, values ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error, want one")
	}
	msg := err.Error()
	for _, name := range named {
		if !strings.Contains(msg, name) {
			t.Errorf("the error does not name %s: %q", name, msg)
		}
	}
	for _, name := range absent {
		if strings.Contains(msg, name) {
			t.Errorf("the error names %s, which is fine: %q", name, msg)
		}
	}
	for _, v := range values {
		if v != "" && strings.Contains(msg, v) {
			t.Errorf("the error repeats %q: %q", v, msg)
		}
	}
}

// Criterion 3, for the server.
func TestLoadRefusesAFaultyCredentialFile(t *testing.T) {
	for _, variable := range []string{config.DatabasePasswordFileVar, config.ClientSecretFileVar} {
		for _, fault := range faultyFiles() {
			t.Run(variable+" "+fault.name, func(t *testing.T) {
				setBase(t)
				value, contents := fault.make(t)
				set(t, variable, value)
				_, err := config.Load()
				other := config.ClientSecretFileVar
				if variable == config.ClientSecretFileVar {
					other = config.DatabasePasswordFileVar
				}
				assertNames(t, err, []string{variable}, []string{other}, value, contents)
			})
		}
	}
}

func TestLoadReportsEveryFaultOfTheCredentialsAtOnce(t *testing.T) {
	setBase(t)
	set(t, config.DatabasePasswordFileVar, "")
	set(t, config.ClientSecretFileVar, filepath.Join(t.TempDir(), "no-such-file"))
	set(t, config.ListenAddrVar, "nonsense")
	_, err := config.Load()
	assertNames(t, err,
		[]string{config.DatabasePasswordFileVar, config.ClientSecretFileVar, config.ListenAddrVar}, nil)
}

// Criterion 4.
func TestLoadRefusesADatabaseURLWithAPasswordOrNoUser(t *testing.T) {
	const pw = "url-password-93"
	cases := []struct{ name, value string }{
		{"password before the at sign", "postgres://app:" + pw + "@host:5432/db"},
		{"password and a query", "postgres://app:" + pw + "@host:5432/db?sslmode=disable"},
		{"password as a query parameter", "postgres://app@host:5432/db?password=" + pw},
		{"password parameter among others", "postgres://app@host:5432/db?sslmode=disable&password=" + pw},
		{"no user", "postgres://host:5432/db"},
		{"empty user", "postgres://@host:5432/db"},
		{"password and no user", "postgres://:" + pw + "@host:5432/db"},
		{"user as a query parameter", "postgres://app@host:5432/db?user=other"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setBase(t)
			set(t, config.DatabaseURLVar, tc.value)
			_, err := config.Load()
			assertNames(t, err, []string{config.DatabaseURLVar}, nil, pw, tc.value, dbPassword)
		})
	}
}

// Criterion 5.
func TestLoadDoesNotReadTheClientSecretVariable(t *testing.T) {
	const old = "old-style-secret-55"
	t.Run("file unset", func(t *testing.T) {
		setBase(t)
		set(t, config.ClientSecretFileVar, "")
		t.Setenv("GOOGLE_CLIENT_SECRET", old)
		_, err := config.Load()
		assertNames(t, err, []string{config.ClientSecretFileVar}, nil, old)
	})
	t.Run("file set", func(t *testing.T) {
		setBase(t)
		t.Setenv("GOOGLE_CLIENT_SECRET", old)
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.ClientSecret != "client-secret-value" {
			t.Errorf("ClientSecret = %q, want the file's", cfg.ClientSecret)
		}
	})
}

// setMigration gives the migration step's settings valid values.
func setMigration(t *testing.T) {
	t.Helper()
	set(t, config.DatabaseURLVar, "postgres://app@host:5432/db?sslmode=disable&application_name=nommie")
	set(t, config.DatabasePasswordFileVar, writeCredential(t, "app-pw\n"))
	set(t, config.DatabaseOwnerVar, "owner")
	set(t, config.DatabaseOwnerPasswordFileVar, writeCredential(t, "o@w/n:er\n\n"))
}

// Criterion 6.
func TestLoadMigrationGivesTheOwnersURLAndTheRestrictedRole(t *testing.T) {
	setMigration(t)
	m, err := config.LoadMigration()
	if err != nil {
		t.Fatalf("LoadMigration: %v", err)
	}
	assertURL(t, m.OwnerURL, "owner", "o@w/n:er", "host", "5432", "db",
		url.Values{"sslmode": {"disable"}, "application_name": {"nommie"}})
	if m.Role != "app" || m.RolePassword != "app-pw" {
		t.Errorf("Role, RolePassword = %q, %q, want %q, %q", m.Role, m.RolePassword, "app", "app-pw")
	}
}

func TestLoadMigrationNeedsNoSignInSettings(t *testing.T) {
	setMigration(t)
	for _, name := range []string{config.PublicURLVar, config.IssuerURLVar, config.ClientIDVar, config.ClientSecretFileVar, config.ListenAddrVar} {
		set(t, name, "")
	}
	if _, err := config.LoadMigration(); err != nil {
		t.Fatalf("LoadMigration: %v", err)
	}
}

func TestLoadMigrationRefusesAFaultyCredentialFile(t *testing.T) {
	for _, variable := range []string{config.DatabasePasswordFileVar, config.DatabaseOwnerPasswordFileVar} {
		for _, fault := range faultyFiles() {
			t.Run(variable+" "+fault.name, func(t *testing.T) {
				setMigration(t)
				value, contents := fault.make(t)
				set(t, variable, value)
				_, err := config.LoadMigration()
				other := config.DatabaseOwnerPasswordFileVar
				if variable == config.DatabaseOwnerPasswordFileVar {
					other = config.DatabasePasswordFileVar
				}
				assertNames(t, err, []string{variable}, []string{other}, value, contents)
			})
		}
	}
}

func TestLoadMigrationRefusesADatabaseURLWithAPasswordOrNoUser(t *testing.T) {
	const pw = "url-password-93"
	for _, value := range []string{
		"postgres://app:" + pw + "@host:5432/db",
		"postgres://app@host:5432/db?password=" + pw,
		"postgres://host:5432/db",
	} {
		t.Run(value, func(t *testing.T) {
			setMigration(t)
			set(t, config.DatabaseURLVar, value)
			_, err := config.LoadMigration()
			assertNames(t, err, []string{config.DatabaseURLVar}, nil, pw, value)
		})
	}
}

func TestLoadMigrationRefusesAMissingOwner(t *testing.T) {
	setMigration(t)
	set(t, config.DatabaseOwnerVar, "")
	_, err := config.LoadMigration()
	assertNames(t, err, []string{config.DatabaseOwnerVar}, []string{config.DatabaseOwnerPasswordFileVar})
}

func TestLoadMigrationRefusesTheSameRoleForBoth(t *testing.T) {
	setMigration(t)
	set(t, config.DatabaseOwnerVar, "app")
	_, err := config.LoadMigration()
	assertNames(t, err, []string{config.DatabaseOwnerVar}, nil, "o@w/n:er", "app-pw")
}

func TestLoadMigrationReportsEveryFaultAtOnce(t *testing.T) {
	setMigration(t)
	set(t, config.DatabaseOwnerVar, "")
	set(t, config.DatabasePasswordFileVar, "")
	set(t, config.DatabaseOwnerPasswordFileVar, "")
	_, err := config.LoadMigration()
	assertNames(t, err,
		[]string{config.DatabaseOwnerVar, config.DatabasePasswordFileVar, config.DatabaseOwnerPasswordFileVar}, nil)
}
