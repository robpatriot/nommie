package deployscripts_test

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// What deploy/scripts/status printed reaches psql on standard input, in
// base64, and is on no command line.

// statusStandIn takes the place of deploy/scripts/status and prints a file of
// the test's.
const statusStandIn = `#!/bin/bash
cat "$STATUS_TEXT"
`

// refusedDeploy runs a deploy of check that ends at once, with nothing stored,
// and so writes its report, with status printing text.
func refusedDeploy(st *stage, text string) (result, error) {
	st.eng.fresh()
	path := filepath.Join(st.tmp, "status-text")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return result{}, err
	}
	return st.runWith([]string{"IMAGE_TAG=" + deployTag, "STATUS_TEXT=" + path}, "", "deploy", "check"), nil
}

// statusStored is what the one report written holds as status, or a fault of
// how it reached psql.
func statusStored(st *stage) (string, string) {
	calls := st.eng.psqlCalls()
	if len(calls) != 1 {
		return "", "want one call into Postgres's container"
	}
	c := calls[0]
	if c.statusFault != "" {
		return "", c.statusFault
	}
	for name, value := range map[string]string{"started_by": "manual", "exit_code": "1", "tag": deployTag, "version": "none"} {
		if c.vars[name] != value {
			return "", "the -v variable " + name + " is " + c.vars[name] + "; want " + value
		}
	}
	// Nothing but what psql is always run with, so no argument can hold any
	// part of the text.
	want := []string{"psql", "-X", "-q", "-U", "nommie", "-d", "nommie"}
	if !slices.Equal(c.others, want) {
		return "", "the other arguments of psql are " + strings.Join(c.others, " ")
	}
	if !strings.Contains(c.stdin, "convert_from(decode(:'status_base64', 'base64'), 'UTF8')") {
		return "", "the statement does not decode status_base64: " + c.stdin
	}
	return c.status, ""
}

func statusTextStage(tb testing.TB) *stage {
	tb.Helper()
	st := newStage(tb)
	st.write("deploy/scripts/status", statusStandIn, 0o755)
	return st
}

func TestDeployPassesStatusToPsqlAsItWasPrinted(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"quotes":                  `it's "quoted" ''' """`,
		"backslashes":             `a\b \\ \' \set x \! true \.`,
		"colons":                  `:'tag' :"version" :exit_code ::text a:b`,
		"dollars":                 `$HOME ${PATH} $(true) $$ $1`,
		"several lines":           "one\n\ntwo\r\n\tthree\n\\q\nfour",
		"trailing newlines":       "one\ntwo\n\n\n",
		"not ASCII":               "nom d'été — 名前 ✓ ü@exämple.org",
		"long":                    strings.Repeat("SITE_ADMIN_EMAIL: someone@example.com\n", 3000),
		"nothing":                 "",
		"an end of the statement": "'); DROP TABLE deploy_report; --",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := statusTextStage(t)
			res, err := refusedDeploy(st, text)
			if err != nil {
				t.Fatal(err)
			}
			got, fault := statusStored(st)
			if fault != "" {
				t.Fatalf("%s; exit %d, stderr %q", fault, res.code, res.stderr)
			}
			if want := strings.TrimRight(text, "\n"); got != want {
				t.Errorf("status stored %q; want %q", got, want)
			}
		})
	}
}

func TestDeployStoresAnyStatusExactly(t *testing.T) {
	t.Parallel()
	st := statusTextStage(t)
	// Anything but NUL, which no shell variable holds.
	chars := []rune("aZ09 \n\r\t'\"\\:$`(){};=!?*&|<>#%@.,-_/é名✓\x01\x7f")
	rapid.Check(t, func(rt *rapid.T) {
		text := string(rapid.SliceOfN(rapid.SampledFrom(chars), 0, 300).Draw(rt, "status"))
		res, err := refusedDeploy(st, text)
		if err != nil {
			rt.Fatal(err)
		}
		got, fault := statusStored(st)
		if fault != "" {
			rt.Fatalf("%s; exit %d, stderr %q", fault, res.code, res.stderr)
		}
		if want := strings.TrimRight(text, "\n"); got != want {
			rt.Fatalf("status stored %q; want %q", got, want)
		}
	})
}

// failingBase64 stands for base64: given the status text to encode it prints
// a part of an encoding and fails, and otherwise runs the real one, which the
// deploy's other scripts and the stand-in for docker use.
const failingBase64 = `#!/bin/bash
input=$(mktemp)
trap 'rm -f "$input"' EXIT
cat >"$input"
if grep -q quite-unlikely-line "$input"; then
  printf cGFydGlhbA==
  exit 1
fi
REAL "$@" <"$input"
`

func TestDeployStoresAnEmptyStatusWhenBase64CannotEncodeIt(t *testing.T) {
	t.Parallel()
	const said = "the report of this deploy is stored without what deploy/scripts/status printed: base64 could not encode it"
	const marker = "quite-unlikely-line"
	const email = "report.sentinel@example.invalid"
	for _, c := range []struct {
		name  string
		extra []string
		code  int
	}{
		{"the deploy succeeds", nil, 0},
		{"the deploy fails", []string{"DOCKER_ASK_SITE_EXIT=7"}, 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "local")
			real, err := exec.LookPath("base64")
			if err != nil {
				t.Fatal(err)
			}
			body := strings.Replace(failingBase64, "REAL", real, 1)
			if err := os.WriteFile(filepath.Join(st.eng.bin, "base64"), []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
			st.write("deploy/scripts/status", "#!/bin/bash\nprintf '%s\\n' '"+marker+": one' 'SITE_ADMIN_EMAIL: "+email+"'\n", 0o755)
			res := st.deployRun("local", c.extra...)
			if res.code != c.code {
				t.Errorf("exit %d, stderr %q; want %d", res.code, res.stderr, c.code)
			}
			got := st.wantReport(t, "local", map[string]string{
				"started_by": "manual", "exit_code": strconv.Itoa(c.code), "tag": deployTag, "version": "none",
			})
			if got.status != "" {
				t.Errorf("status stored %q; want it empty", got.status)
			}
			line := regexp.MustCompile(`(?m)^\d{2}:\d{2}:\d{2} deploy: ` + regexp.QuoteMeta(said) + `$`)
			if n := len(line.FindAllString(res.stderr, -1)); n != 1 {
				t.Errorf("stderr %q holds the line %q %d times; want once", res.stderr, said, n)
			}
			for _, part := range []string{marker, email, "cGFydGlhbA"} {
				if strings.Contains(res.stderr, part) {
					t.Errorf("the log holds %q: %q", part, res.stderr)
				}
			}
			if n := len(notStored.FindAllString(res.stderr, -1)); n != 0 {
				t.Errorf("stderr %q says the report was not stored", res.stderr)
			}
			st.wantNoLock(t, "local")
		})
	}
}

// recordingTool stands for a command on PATH: it records its arguments and
// runs the real one.
const recordingTool = `#!/bin/bash
printf '%s\n' "${0##*/}" "$@" >> "$ARGV_LOG"
exec REAL "$@"
`

// Neither the commands a deploy runs nor those of the status it asks have an
// argument that holds a line of status, its emails, or its base64.
func TestDeployPutsStatusOnNoCommandLine(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			argv := filepath.Join(st.tmp, "argv.log")
			for _, tool := range []string{
				"awk", "base64", "cat", "cut", "env", "grep", "head", "iconv", "jq", "openssl", "printf",
				"sed", "sort", "tail", "tee", "timeout", "tr", "wc", "xargs",
			} {
				real, err := exec.LookPath(tool)
				if err != nil {
					continue
				}
				body := strings.Replace(recordingTool, "REAL", real, 1)
				if err := os.WriteFile(filepath.Join(st.eng.bin, tool), []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			const marker = "quite-unlikely-line"
			const email = "report.sentinel@example.invalid"
			st.write("deploy/scripts/status", "#!/bin/bash\nprintf '%s\\n' '"+marker+": one' 'SITE_ADMIN_EMAIL: "+email+"'\n", 0o755)
			res := st.deployRun(environment, "ARGV_LOG="+argv)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			calls := st.eng.psqlCalls()
			want := marker + ": one\nSITE_ADMIN_EMAIL: " + email
			if len(calls) != 1 || calls[0].status != want {
				t.Fatalf("calls into Postgres %v; want one holding the status %q", calls, want)
			}
			recorded := readText(t, argv) + readText(t, st.eng.log)
			if !strings.Contains(recorded, "timeout") {
				t.Fatal("no command line was recorded")
			}
			encoded := base64.StdEncoding.EncodeToString([]byte(want))
			for _, part := range []string{marker, email, encoded[:20]} {
				if strings.Contains(recorded, part) {
					t.Errorf("a command line holds %q:\n%s", part, recorded)
				}
			}
		})
	}
}
