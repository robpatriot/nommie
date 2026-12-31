package deployscripts_test

import (
	"path/filepath"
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
	const record = "abc123 1767312000 0 all history no"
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
		"stored-values": {{"stored-values"}, {"stored-values", env, "x"}, {"stored-values", bad}},
		"dns-label":     {{"dns-label", "example.com"}, {"dns-label", "example.com", "example.com", "x"}},
		"image-record":  {{"image-record", "image"}, {"image-record", "image", "tag", "x"}},
		"schema-record": {{"schema-record"}, {"schema-record", env, "x"}, {"schema-record", bad}},
		"serves": {
			{"serves", env, "", record}, {"serves", env, "", record, "", "x"}, {"serves", bad, "", record, ""},
		},
		// --once where the arguments allow it, so that a call wrongly taken
		// ends and does not poll for ever.
		"poll": {
			{"poll"}, {"poll", env, "--once", "x"}, {"poll", env, "x"},
			{"poll", bad, "--once"}, {"poll", "local", "--once"},
		},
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
