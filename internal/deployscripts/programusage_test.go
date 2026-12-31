package deployscripts_test

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// program runs the stage's program with these arguments, as the image does.
func (st *stage) program(args ...string) result {
	st.tb.Helper()
	return run(st.deploy, st.env(), "", filepath.Join(st.deploy, "deployer"), args...)
}

// A wrong call ends with 2, which a caller reads as usage and nothing else, and
// touches nothing.
func TestProgramWrongArguments(t *testing.T) {
	t.Parallel()
	const env, bad = "staging", "Bad_name"
	cases := map[string][][]string{
		"none":    {{}},
		"unknown": {{"frobnicate"}, {"frobnicate", env}},
		"status":  {{"status"}, {"status", env, "x"}, {"status", bad}},
		"check":   {{"check"}, {"check", env, "x"}, {"check", bad}, {"check", "local"}},
		"values": {
			{"values"}, {"values", env}, {"values", env, "show", "x"}, {"values", env, "drop"},
			{"values", bad, "show"}, {"values", bad, "set"},
		},
		"resume": {{"resume"}, {"resume", env, "x"}, {"resume", bad}},
		"unlock": {{"unlock"}, {"unlock", env, "x"}, {"unlock", bad}},
		"version": {
			{"version"}, {"version", "bogus"},
			{"version", "check"}, {"version", "check", "v2027.1.1", "x"},
			{"version", "highest"}, {"version", "highest", "all"},
			{"version", "highest", "releases", "--every"}, {"version", "highest", "releases", "--all", "x"},
		},
		"lock": {
			{"lock"}, {"lock", "steal", env},
			{"lock", "take", env}, {"lock", "take", env, "what", "x"}, {"lock", "take", bad, "what"},
			{"lock", "release", env}, {"lock", "release", env, "id", "x"}, {"lock", "release", bad, "id"},
		},
		// --once where the arguments allow it, so that a call wrongly taken
		// ends and does not poll for ever.
		"poll": {
			{"poll"}, {"poll", env, "--once", "x"}, {"poll", env, "x"},
			{"poll", bad, "--once"}, {"poll", "local", "--once"},
		},
		// down --volumes would delete the logs.
		"monitoring": {
			{"monitoring"}, {"monitoring", env}, {"monitoring", bad, "up"}, {"monitoring", bad, "logs", "backend"},
			{"monitoring", env, "start"},
			{"monitoring", env, "up", "x"}, {"monitoring", env, "down", "x"},
			{"monitoring", env, "up", "--volumes"}, {"monitoring", env, "down", "--volumes"},
			{"monitoring", env, "down", "-v"}, {"monitoring", env, "--volumes", "down"},
			{"monitoring", env, "logs"}, {"monitoring", env, "logs", ""},
			{"monitoring", env, "logs", "--tail"}, {"monitoring", env, "logs", "--help"},
			{"--volumes", "monitoring", env, "down"}, {"--frobnicate", "monitoring", env, "up"},
		},
		"upstream": {{"upstream"}, {"upstream", "loki", "alloy"}, {"upstream", ""}},
	}
	for name, calls := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			// Without it poll refuses every call, whatever its arguments.
			st.eng.set("ACCEPTS", "releases")
			for _, args := range calls {
				res := st.program(args...)
				if res.code != 2 || res.stdout != "" {
					t.Errorf("%q: exit %d, stdout %q, stderr %q; want 2 and nothing on standard output",
						args, res.code, res.stdout, res.stderr)
				}
			}
			if docker := st.eng.calls(""); len(docker) != 0 {
				t.Errorf("docker was called: %q", docker)
			}
		})
	}
}

// wantUsageLine checks a refusal of usage: exit 2, one line on standard error
// and nothing on standard output.
func wantUsageLine(t *testing.T, call string, res result) {
	t.Helper()
	line := strings.TrimSuffix(res.stderr, "\n")
	if res.code != 2 || res.stdout != "" || line == "" || strings.Contains(line, "\n") {
		t.Errorf("%s: exit %d, stdout %q, stderr %q; want 2 and one line on standard error",
			call, res.code, res.stdout, res.stderr)
	}
}

// wantNothingAsked checks that neither Docker nor the registry was.
func (d *deployerStage) wantNothingAsked(t *testing.T) {
	t.Helper()
	if docker := d.eng.calls(""); len(docker) != 0 {
		t.Errorf("docker was called: %q", docker)
	}
	if n := d.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times", n)
	}
}

// The stage could deploy, so that a call wrongly taken is seen at Docker.
func TestProgramWrongDeployCalls(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	d.readyToDeploy()
	image := hostOf(d.reg.srv) + "/owner/nommie-backend:" + wholeCommit
	const next = "v2027.3.1"
	for _, args := range [][]string{
		{"up"},
		{"up", "Bad_name"},
		{"up", "check", next, "x"},
		{"up", "check", "latest"},
		{"up", "check", "--once"},
		{"--frobnicate", "up", "check"},
		{"--frobnicate", "monitoring", "check", "up"},
		{"down"},
		{"down", "check", "x"},
		{"down", "Bad_name"},
		{"down", "check", "--images-on-host"},
		{"ask-site"},
		{"ask-site", "https://localhost:1", "x"},
		{"ask-site", "https://localhost:1", "--once"},
		{"ask-registry"},
		{"ask-registry", image, "x"},
		{"ask-registry", image, "--all"},
		{"ask-registry", "nommie-backend:tag"},
		{"ask-registry", hostOf(d.reg.srv) + "/owner/nommie-backend"},
	} {
		wantUsageLine(t, strings.Join(args, " "), d.program(args...))
	}

	type setting struct {
		set  []string
		args []string
	}
	var settings []setting
	for _, up := range [][]string{{"up", "check"}, {"up", "check", next}} {
		settings = append(settings,
			setting{[]string{"DEPLOY_STARTED_BY=automatic"}, append(slices.Clone(up), "--images-on-host")},
			setting{[]string{"DEPLOY_STARTED_BY=poller"}, up},
		)
	}
	for _, value := range []string{"0", "-1", "x", "1.5", " 5", "1234567890"} {
		for _, name := range []string{"ROLLBACK_TIMEOUT", "POLLER_TIMEOUT", "REPORT_TIMEOUT", "DOWN_TIMEOUT"} {
			settings = append(settings, setting{[]string{name + "=" + value}, []string{"up", "check"}})
		}
		settings = append(settings, setting{[]string{"DOWN_TIMEOUT=" + value}, []string{"down", "check"}})
	}
	for _, s := range settings {
		res := run(d.deploy, d.env(s.set...), "", filepath.Join(d.deploy, "deployer"), s.args...)
		wantUsageLine(t, strings.Join(append(s.set, s.args...), " "), res)
	}

	d.wantNothingAsked(t)
}

// A time limit is read by the command it limits alone, and a flag may stand
// before the command's words.
func TestProgramSettingsOfOtherCommandsAreNotRead(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	// No network is left over, so down has nothing to wait for.
	d.eng.set("DOCKER_NETWORK_UP", "stack")
	bad := []string{"ROLLBACK_TIMEOUT=x", "POLLER_TIMEOUT=x", "REPORT_TIMEOUT=x", "DOWN_TIMEOUT=x"}
	for _, c := range []struct {
		name string
		set  []string
		args []string
	}{
		{"unlock", bad, []string{"unlock", "check"}},
		{"handover", bad, []string{"--images-on-host", "up", "check", "v2027.3.1"}},
		{"down", bad[:3], []string{"down", "check"}},
		{"longest", []string{"DOWN_TIMEOUT=999999999"}, []string{"down", "check"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			// A command that wrongly waits is ended.
			res := run(d.deploy, d.env(c.set...), "", "timeout", append([]string{"20", filepath.Join(d.deploy, "deployer")}, c.args...)...)
			if res.code != 0 {
				t.Errorf("%q %q: exit %d, stderr %q; want 0", c.set, c.args, res.code, res.stderr)
			}
		})
	}
}

// The help lists the commands that a person or a service runs, and none of
// those that a deploy or a script alone asks.
func TestProgramHelp(t *testing.T) {
	t.Parallel()
	d := newDeployerStage(t, wholeCommit)
	for _, args := range [][]string{{"--help"}, {"-h"}, {"up", "check", "--help"}, {"-h", "down"}} {
		res := d.program(args...)
		if res.code != 0 || res.stderr != "" {
			t.Errorf("%q: exit %d, stderr %q; want 0 and the help on standard output", args, res.code, res.stderr)
		}
		for _, name := range []string{"up", "down", "resume", "unlock", "check", "values", "status", "poll", "monitoring"} {
			if !regexp.MustCompile(`(?m)^  ` + name + ` <`).MatchString(res.stdout) {
				t.Errorf("%q: the help does not describe %s:\n%s", args, name, res.stdout)
			}
		}
		if m := regexp.MustCompile(`ask-site|ask-registry|(?m:^  (version|lock|upstream) )`).FindString(res.stdout); m != "" {
			t.Errorf("%q: the help holds %q", args, m)
		}
	}
	d.wantNothingAsked(t)
}

// upstream reads the list on standard input, from any folder, and calls no
// Docker.
func TestProgramUpstream(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	const list = "# a list\nFROM example/loki:1@sha256:aa AS loki\n"
	upstream := func(name string) result {
		return run(t.TempDir(), st.env(), list, filepath.Join(st.deploy, "deployer"), "upstream", name)
	}
	if res := upstream("loki"); res.code != 0 || res.stdout != "example/loki:1@sha256:aa\n" {
		t.Errorf("loki: exit %d, stdout %q, stderr %q; want 0 and its image", res.code, res.stdout, res.stderr)
	}
	if res := upstream("nginx"); res.code != 1 || res.stdout != "" || !strings.Contains(res.stderr, "nginx") {
		t.Errorf("nginx: exit %d, stdout %q, stderr %q; want 1 and the name on standard error", res.code, res.stdout, res.stderr)
	}
	if docker := st.eng.calls(""); len(docker) != 0 {
		t.Errorf("docker was called: %q", docker)
	}
}

// Docker may give the name a container was started under with a digest.
func TestProgramVersionOfANameWithADigest(t *testing.T) {
	t.Parallel()
	const digest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for name, c := range map[string]struct{ ref, want string }{
		"a version tag": {"localhost:5000/owner/nommie-deployer:v2027.3.1" + digest, "v2027.3.1"},
		"no tag":        {"localhost:5000/owner/nommie-deployer" + digest, "none"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDeployerStage(t, wholeCommit)
			d.readyToDeploy()
			d.eng.set("DOCKER_SELF_IMAGE", c.ref)
			res := d.deployer([]string{"HOSTNAME=0123abcd4567"}, "up", "local")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got, want := d.deployed(), "succeeded, started by manual, tag "+wholeCommit+", version "+c.want+"\n"; got != want {
				t.Errorf("deployed %q; want %q", got, want)
			}
		})
	}
}

// poll's settings are refused as its arguments are, before Docker or the
// registry is asked. An empty number stands for its default.
func TestProgramWrongPollSettings(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	cases := [][]string{
		nil, // ACCEPTS missing
		{"ACCEPTS=all"},
	}
	for _, name := range []string{"POLL_INTERVAL", "CHECK_TIMEOUT", "LIST_TAGS_PAGE"} {
		for _, value := range []string{"0", "x", "1.5", " 5", "1234567890"} {
			cases = append(cases, []string{"ACCEPTS=releases", name + "=" + value})
		}
	}
	for _, settings := range cases {
		res := p.runWith(settings, "", "poll", plEnv, "--once")
		if res.code != 2 || res.stdout != "" {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want 2 and nothing on standard output",
				settings, res.code, res.stdout, res.stderr)
		}
	}
	if docker := p.eng.calls(""); len(docker) != 0 {
		t.Errorf("docker was called: %q", docker)
	}
	if n := p.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times", n)
	}

	p.wantStarted(t, p.look("releases", "POLL_INTERVAL=", "CHECK_TIMEOUT=", "LIST_TAGS_PAGE="), "v2027.3.1")
}

// Local staging has no stored values: that is a refusal, not a wrong call.
func TestProgramValuesForLocalAreRefused(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	for _, verb := range []string{"set", "show"} {
		if res := st.program("values", "local", verb); res.code != 1 {
			t.Errorf("values local %s: exit %d, stderr %q; want 1", verb, res.code, res.stderr)
		}
	}
	if docker := st.eng.calls(""); len(docker) != 0 {
		t.Errorf("docker was called: %q", docker)
	}
}
