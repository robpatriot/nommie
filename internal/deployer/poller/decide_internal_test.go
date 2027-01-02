package poller

import (
	"slices"
	"testing"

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
