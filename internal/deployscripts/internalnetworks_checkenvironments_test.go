package deployscripts_test

import (
	"regexp"
	"testing"
)

// scripts/check-environments fails, naming the network as not internal, when
// any one definition of the data network or of the publish step's network lacks
// `internal: true`.
func TestCheckEnvironmentsRequiresInternalNetworks(t *testing.T) {
	const internal = "    internal: true\n"
	// The data network's definition, the same in each file that has it.
	const dataName = "    name: ${STACK:?}_default\n"

	cases := []struct {
		name string
		edit networkEdit
	}{
		{"the data network in postgres.yaml alone", networkEdit{"postgres.yaml", dataName + internal, dataName}},
		{"the data network in stack.yaml alone", networkEdit{"stack.yaml", dataName + internal, dataName}},
		{"the publish step's network", networkEdit{"publish.yaml", internal, ""}},
	}
	for _, c := range cases {
		t.Run("not internal: "+c.name, func(t *testing.T) {
			t.Parallel()
			out := checkWithEdit(t, c.edit)
			// Both networks are the one called default in their stack files.
			named := regexp.MustCompile(`(?m)^check-environments: .*network \S*default\b.* is not internal`)
			if !named.MatchString(out) {
				t.Errorf("check-environments said\n%s\nwant it to say the network default is not internal", out)
			}
		})
	}
}
