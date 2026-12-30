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
		"tags": {{"tags"}, {"tags", "registry.example.invalid/owner/name", "x"}},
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
		"store-hold": {
			{"store-hold", env, "v2027.1.1"}, {"store-hold", env, "v2027.1.1", "why", "x"},
			{"store-hold", bad, "v2027.1.1", "why"},
		},
	}
	for name, calls := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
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
