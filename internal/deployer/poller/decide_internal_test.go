package poller

import (
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

func TestConsidered(t *testing.T) {
	t.Parallel()
	const commit = "0123456789abcdef0123456789abcdef01234567"
	all := []string{"v2027.10.1", "v2027.10.1-rc.1", "v2027.9.1", "v2027.2.1"}
	for name, c := range map[string]struct {
		accepted          []string
		running, recorded string
		want              []string
	}{
		"above the running":                       {all, "v2027.9.1", "", all[:2]},
		"above the recorded":                      {all, "", "v2027.10.1-rc.1", all[:1]},
		"above the running, the higher":           {all, "v2027.9.1", "v2027.2.1", all[:2]},
		"above the recorded, the higher":          {all, "v2027.2.1", "v2027.9.1", all[:2]},
		"a commit sets no floor beside a version": {all, commit, "v2027.2.1", all[:3]},
		"with no floor, the highest alone":        {all, commit, "", all[:1]},
		"a floor that is not listed":              {all, "v2027.9.2", "", all[:2]},
		"none above the floor":                    {all, "v2027.10.1", "", nil},
		"no version accepted":                     {nil, "", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, v := range considered(version.Descending(c.accepted, version.Candidates), c.running, c.recorded) {
				got = append(got, v.String())
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("considered %v; want %v", got, c.want)
			}
		})
	}
}

// The rule itself is schema.Serves: here is that each fact reaches it, and an
// image with no whole record.
func TestJudge(t *testing.T) {
	t.Parallel()
	whole := func(at, boundary int64) Build {
		return Build{Version: "v2027.2.1", Whole: true, Record: schema.Record{
			Tag: "v2027.2.1", CommitTime: at, BoundaryTime: boundary, BoundaryName: "v2027.1.1", Reason: schema.Removal,
		}}
	}
	running := &schema.Backend{Tag: "run0", CommitTime: 1000}
	newer := whole(3000, 1500).Record
	for name, c := range map[string]struct {
		build   Build
		running *schema.Backend
		stored  *schema.Record
		allowed bool
	}{
		"the schema serves the running backend": {whole(2000, 1000), running, nil, true},
		"it does not":                           {whole(2000, 1001), running, nil, false},
		"no backend runs":                       {whole(2000, 1001), nil, nil, true},
		"the database's newer schema does not":  {whole(2000, 1000), running, &newer, false},
		"no whole record":                       {Build{Version: "v2027.2.1"}, nil, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := judge("staging", c.build, c.running, c.stored)
			if got.Allowed != c.allowed || (got.Refusal == "") != c.allowed {
				t.Errorf("verdict %+v; want allowed %v, and a reason when it is not", got, c.allowed)
			}
		})
	}
}

func TestNeeds(t *testing.T) {
	t.Parallel()
	for output, want := range map[string]string{
		"": "", "\n \n": "", "a is missing\n": "a is missing",
		"\na is missing\n\nthe secret b is missing": "a is missing; the secret b is missing",
	} {
		if got := needs(output); got != want {
			t.Errorf("needs(%q) = %q; want %q", output, got, want)
		}
	}
}
