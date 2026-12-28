package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

const emailsVariable = "SITE_ALLOWED_EMAILS"

func valuesConfig(environment string) string { return fmt.Sprintf(valuesOf, environment) }

func (st *stage) set(environment, content string) result {
	return st.run(content, "values", environment, "set")
}

func (st *stage) show(environment string) result {
	return st.run("", "values", environment, "show")
}

// withLine returns the example with the first line of a variable replaced by
// line, or left out when line is empty.
func withLine(example, variable, line string) string {
	lines := strings.Split(example, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, variable+"=") {
			if line == "" {
				lines = append(lines[:i], lines[i+1:]...)
			} else {
				lines[i] = line
			}
			break
		}
	}
	return strings.Join(lines, "\n")
}

// Criterion 14: what set stores, show prints back exactly, and a second set
// replaces the first. Criterion 16: any value without a quote or a carriage
// return is taken literally, to the end of the line, whatever it holds.
func TestValuesSetThenShowIsExactAndLiteral(t *testing.T) {
	t.Parallel()
	variables := exampleVariables(t)
	st := newStage(t)
	alphabet := []rune("abcXYZ019 $*?\\#=&;|<>(){}[]~!%^-_.:/@,+`")
	nonSpace := []rune(strings.ReplaceAll(string(alphabet), " ", ""))
	genContent := func(rt *rapid.T, label string) (string, map[string]string) {
		type line struct {
			key  int
			text string
		}
		var lines []line
		values := map[string]string{}
		record := rapid.SampledFrom(wordVariables["SITE_DNS_RECORD"]).Draw(rt, label+" record")
		// The zone has rules of its own: draw a valid name, or nothing where
		// the record is manual. A site in a zone lies in it.
		zone := ""
		if record != "manual" || rapid.Bool().Draw(rt, label+" has a zone") {
			zone = rapid.StringMatching(`[a-z0-9]{1,10}(\.[a-z0-9]{1,10}){1,3}`).Draw(rt, label+" zone")
		}
		// SITE_HOST is a DNS name, with a zone or without.
		host := ""
		if zone == "" {
			host = rapid.StringMatching(`[a-z0-9]{1,10}(\.[a-z0-9]{1,10}){0,3}`).Draw(rt, label+" host")
		} else {
			host = zone
			if rapid.Bool().Draw(rt, label+" host below the zone") {
				host = rapid.StringMatching(`[a-z0-9]{1,10}(\.[a-z0-9]{1,10}){0,2}`).Draw(rt, label+" host prefix") + "." + zone
			}
		}
		for _, v := range variables {
			value := ""
			if v == "SITE_DNS_RECORD" {
				value = record
			} else if v == "SITE_DNS_ZONE" {
				value = zone
			} else if v == "SITE_HOST" {
				value = host
			} else if words, ok := wordVariables[v]; ok {
				value = rapid.SampledFrom(words).Draw(rt, label+" word of "+v)
			} else if v == pollIntervalName || v == "SITE_BACKENDS" {
				value = rapid.StringMatching(`[1-9][0-9]{0,8}`).Draw(rt, label+" number of "+v)
			} else if v != emailsVariable || rapid.Bool().Draw(rt, label+" has "+v) {
				first := rapid.SampledFrom(nonSpace).Draw(rt, label+" first of "+v)
				rest := rapid.SliceOfN(rapid.SampledFrom(alphabet), 0, 20).Draw(rt, label+" rest of "+v)
				value = string(first) + string(rest)
			}
			values[v] = value
			lines = append(lines, line{rapid.IntRange(0, 100).Draw(rt, label+" place of "+v), v + "=" + value})
		}
		for range rapid.IntRange(0, 4).Draw(rt, label+" extras") {
			text := rapid.SampledFrom([]string{"", "# a comment", "#another=thing", "# SITE_HOST=ignored"}).Draw(rt, label+" extra")
			lines = append(lines, line{rapid.IntRange(0, 100).Draw(rt, label+" place of an extra"), text})
		}
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].key < lines[j].key })
		var out []string
		for _, l := range lines {
			out = append(out, l.text)
		}
		content := strings.Join(out, "\n")
		if rapid.Bool().Draw(rt, label+" final newline") {
			content += "\n"
		}
		return content, values
	}
	rapid.Check(t, func(rt *rapid.T) {
		st.eng.fresh()
		first, _ := genContent(rt, "first")
		second, values := genContent(rt, "second")
		for i, content := range []string{first, second} {
			if res := st.set("check", content); res.code != 0 {
				rt.Fatalf("set %d: exit %d, stderr %q, for %q", i+1, res.code, res.stderr, content)
			}
			if res := st.show("check"); res.code != 0 || res.stdout != content {
				rt.Fatalf("show after set %d: exit %d, stdout %q; want %q", i+1, res.code, res.stdout, content)
			}
		}
		if names := st.eng.configNames(); len(names) != 1 {
			rt.Fatalf("configs after two sets: %v; want the values alone", names)
		}

		// Criterion 18: a deploy reads each value as written.
		st.eng.set("DOCKER_FAIL", "stack:config")
		st.eng.set("DOCKER_NETWORK_UP", "1")
		res := st.runWith([]string{"IMAGE_TAG=tag"}, "", "deploy", "check")
		if len(st.eng.calls("stack config")) == 0 {
			rt.Fatalf("the deploy did not get as far as rendering the stack: exit %d, stderr %q", res.code, res.stderr)
		}
		got := st.eng.configEnv()
		for v, want := range values {
			if got[v] != want {
				rt.Fatalf("the deploy read %s as %q; want %q", v, got[v], want)
			}
		}
	})
}

// Criterion 16: nothing in a value is run, and $, quotes of another kind and
// * mean nothing. The same values are stored and read back.
func TestValuesNothingInAValueIsRun(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	marker := filepath.Join(t.TempDir(), "ran")
	content := st.example()
	hostile := map[string]string{
		"SITE_CLIENT_ID":   "$HOME and ${PATH} and *",
		"SITE_ADMIN_EMAIL": "`touch " + marker + "` a;touch " + marker,
		emailsVariable:     "*@example.com, $USER",
	}
	for v, value := range hostile {
		content = withLine(content, v, v+"="+value)
	}
	if res := st.set("check", content); res.code != 0 {
		t.Fatalf("set: exit %d, stderr %q", res.code, res.stderr)
	}
	if res := st.show("check"); res.stdout != content {
		t.Errorf("show printed %q; want %q", res.stdout, content)
	}
	st.eng.set("DOCKER_FAIL", "stack:config")
	st.runWith([]string{"IMAGE_TAG=tag"}, "", "deploy", "check")
	got := st.eng.configEnv()
	for v, want := range hostile {
		if got[v] != want {
			t.Errorf("the deploy read %s as %q; want %q", v, got[v], want)
		}
	}
	// A host must be a DNS name, so one like these is refused, by set and by
	// a deploy that finds it stored, and is not run by either.
	host := withLine(st.example(), "SITE_HOST", "SITE_HOST=$(touch "+marker+")")
	if res := st.set("check", host); res.code != 1 {
		t.Errorf("set of a host that runs: exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	st.eng.fresh()
	st.eng.addConfig(valuesConfig("check"), host)
	res := st.runWith([]string{"IMAGE_TAG=tag"}, "", "deploy", "check")
	if fault := notADNSName("$(touch " + marker + ")"); res.code != 1 || !strings.Contains(res.stderr, fault) {
		t.Errorf("deploy of a host that runs: exit %d, stderr %q; want 1 and %q", res.code, res.stderr, fault)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("something in a value was run")
	}
}

// Criterion 15: set is refused, naming each fault, and leaves what was stored.
func TestValuesSetRefusals(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	variables := exampleVariables(t)
	type fault struct {
		content string
		names   []string // what the message must name
	}
	faults := map[string]fault{}
	for _, v := range variables {
		faults["missing "+v] = fault{withLine(example, v, ""), []string{v}}
		if v != emailsVariable {
			faults["empty "+v] = fault{withLine(example, v, v+"="), []string{v}}
		}
	}
	faults["a variable that is not in the example"] = fault{example + "\nNOT_IN_THE_EXAMPLE=1\n", []string{"NOT_IN_THE_EXAMPLE"}}
	faults["three faults at once"] = fault{
		withLine(withLine(example, "SITE_HOST", ""), "SITE_DNS_ZONE", "SITE_DNS_ZONE=") + "\nNOT_IN_THE_EXAMPLE=1\n",
		[]string{"SITE_HOST", "SITE_DNS_ZONE", "NOT_IN_THE_EXAMPLE"},
	}
	faults["two variables missing"] = fault{
		withLine(withLine(example, "SITE_HOST", ""), "SITE_CLIENT_ID", ""),
		[]string{"SITE_HOST", "SITE_CLIENT_ID"},
	}
	for name, content := range map[string]string{
		"a space before the name":             withLine(example, "SITE_HOST", " SITE_HOST=x"),
		"a space before the equals sign":      withLine(example, "SITE_HOST", "SITE_HOST =x"),
		"a space after the equals sign":       withLine(example, "SITE_HOST", "SITE_HOST= x"),
		"a line that is not a setting":        example + "\njust some words\n",
		"a name with no equals sign":          example + "\nSITE_HOST\n",
		"a double quote at the start":         withLine(example, "SITE_HOST", `SITE_HOST="x"`),
		"a single quote at the start":         withLine(example, "SITE_HOST", "SITE_HOST='x'"),
		"a double quote inside":               withLine(example, "SITE_HOST", `SITE_HOST=a"b`),
		"a single quote inside":               withLine(example, "SITE_HOST", "SITE_HOST=a'b"),
		"a carriage return at the end":        withLine(example, "SITE_HOST", "SITE_HOST=x\r"),
		"lines written with carriage returns": strings.ReplaceAll(example, "\n", "\r\n"),
		"nothing at all":                      "",
	} {
		faults[name] = fault{content: content}
	}
	for name, f := range faults {
		t.Run(name, func(t *testing.T) {
			for _, previous := range []string{"", example} {
				st := newStage(t)
				if previous != "" {
					st.eng.addConfig(valuesConfig("check"), previous)
				}
				res := st.set("check", f.content)
				if res.code != 1 {
					t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
				}
				for _, n := range f.names {
					if !strings.Contains(res.stderr, n) {
						t.Errorf("stderr %q does not name %s", res.stderr, n)
					}
				}
				stored, held := st.eng.config(valuesConfig("check"))
				if held != (previous != "") || stored != previous {
					t.Errorf("after the refusal the stored values are %q (held %v); want %q", stored, held, previous)
				}
				st.wantNoLock(t, "check")
			}
		})
	}
}

// Criterion 15: what is allowed. Blank lines and comments, a list of emails
// left empty, and a file with no final newline.
func TestValuesSetAcceptsWhatIsAllowed(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	cases := map[string]string{
		"the example itself":         example,
		"emails left empty":          withLine(example, emailsVariable, emailsVariable+"="),
		"no final newline":           strings.TrimRight(example, "\n"),
		"blank lines and comments":   "\n\n# a comment\n" + example + "\n\n# another\n",
		"a value with an equals":     withLine(example, "SITE_CLIENT_ID", "SITE_CLIENT_ID=a=b=c"),
		"a value with spaces inside": withLine(example, "SITE_CLIENT_ID", "SITE_CLIENT_ID=a  b"),
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			st := newStage(t)
			if res := st.set("check", content); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if res := st.show("check"); res.stdout != content {
				t.Errorf("show printed %q; want %q", res.stdout, content)
			}
			st.wantNoLock(t, "check")
		})
	}
}

// Criterion 17: show with nothing stored exits 1 and names the command that
// stores values.
func TestValuesShowWithNothingStored(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	res := st.show("check")
	if res.code != 1 {
		t.Errorf("exit %d; want 1", res.code)
	}
	if res.stdout != "" {
		t.Errorf("stdout %q; want nothing", res.stdout)
	}
	for _, want := range []string{"values", "check", "set"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q does not mention %q", res.stderr, want)
		}
	}
}

// Criterion 17: local staging has no values: either command is refused.
func TestValuesAreRefusedForLocal(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	if res := st.show("local"); res.code != 1 {
		t.Errorf("show: exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if res := st.set("local", st.example()); res.code != 1 {
		t.Errorf("set: exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if names := st.eng.configNames(); len(names) != 0 {
		t.Errorf("configs %v were made for local", names)
	}
}

func TestValuesUsageErrors(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	for _, args := range [][]string{nil, {"check"}, {"check", "frob"}, {"check", "show", "extra"}} {
		if res := st.run("", "values", args...); res.code != 2 {
			t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
		}
	}
}

// Criterion 18: deploy reads only what is stored.
func TestDeployReadsOnlyTheStoredValues(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	stored := map[string]string{}
	for _, line := range strings.Split(example, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			stored[k] = v
		}
	}
	// start runs a deploy of check that stops at the rendering of the stack, so
	// that what it read can be seen.
	start := func(t *testing.T, content string, extra ...string) (*stage, result) {
		st := newStage(t)
		if content != "" {
			st.eng.addConfig(valuesConfig("check"), content)
		}
		st.eng.set("DOCKER_FAIL", "stack:config")
		return st, st.runWith(append([]string{"IMAGE_TAG=tag"}, extra...), "", "deploy", "check")
	}
	wantRefusedAtOnce := func(t *testing.T, st *stage, res result, names ...string) {
		t.Helper()
		if res.code == 0 {
			t.Fatalf("exit 0; stderr %q", res.stderr)
		}
		for _, n := range names {
			if !strings.Contains(res.stderr, n) {
				t.Errorf("stderr %q does not mention %q", res.stderr, n)
			}
		}
		for _, v := range exampleVariables(t) {
			if !slices.Contains(names, v) && strings.Contains(res.stderr, v) {
				t.Errorf("stderr %q names %s, which is not at fault", res.stderr, v)
			}
		}
		if calls := st.eng.calls("stack"); len(calls) != 0 {
			t.Errorf("a refused deploy ran %v", calls)
		}
		st.wantNoLock(t, "check")
	}

	t.Run("nothing stored names the set command", func(t *testing.T) {
		st, res := start(t, "")
		wantRefusedAtOnce(t, st, res, "values", "set")
	})
	for _, v := range exampleVariables(t) {
		t.Run("missing "+v, func(t *testing.T) {
			st, res := start(t, withLine(example, v, ""))
			wantRefusedAtOnce(t, st, res, v)
		})
		if v == emailsVariable {
			continue
		}
		t.Run("empty "+v, func(t *testing.T) {
			st, res := start(t, withLine(example, v, v+"="))
			wantRefusedAtOnce(t, st, res, v)
		})
	}
	t.Run("empty emails are allowed", func(t *testing.T) {
		st, res := start(t, withLine(example, emailsVariable, emailsVariable+"="))
		if strings.Contains(res.stderr, emailsVariable) {
			t.Errorf("the deploy complains of %s: %q", emailsVariable, res.stderr)
		}
		if len(st.eng.calls("stack config")) == 0 {
			t.Errorf("the deploy stopped before rendering the stack: %q", res.stderr)
		}
		if got := st.eng.configEnv(); got[emailsVariable] != "" {
			t.Errorf("%s is %q; want empty", emailsVariable, got[emailsVariable])
		}
	})
	t.Run("a file of values beside the script and the caller's environment change nothing", func(t *testing.T) {
		st := newStage(t)
		st.write("deploy/check.env", "SITE_HOST=from-a-file\nSITE_CLIENT_ID=from-a-file\n", 0o600)
		st.eng.addConfig(valuesConfig("check"), withLine(example, "SITE_CLIENT_ID", ""))
		st.eng.set("DOCKER_FAIL", "stack:config")
		res := st.runWith([]string{"IMAGE_TAG=tag", "SITE_HOST=from-the-shell", "SITE_CLIENT_ID=from-the-shell"}, "", "deploy", "check")
		wantRefusedAtOnce(t, st, res, "SITE_CLIENT_ID")

		st.eng.fresh()
		st.eng.addConfig(valuesConfig("check"), example)
		st.eng.set("DOCKER_FAIL", "stack:config")
		st.runWith([]string{"IMAGE_TAG=tag", "SITE_HOST=from-the-shell", "SITE_EXTRA=from-the-shell"}, "", "deploy", "check")
		got := st.eng.configEnv()
		for v, want := range stored {
			if got[v] != want {
				t.Errorf("%s is %q in the stack's environment; want the stored %q", v, got[v], want)
			}
		}
		if _, set := got["SITE_EXTRA"]; set {
			t.Error("a SITE_ variable of the caller's reached the stack")
		}
	})
}
