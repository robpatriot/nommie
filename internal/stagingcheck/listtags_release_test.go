//go:build staging && release

package stagingcheck

import (
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/deployer/registry"
)

// Against the real registry, the list holds exactly the tags pushed for an
// image, with a page size below their number.
func TestReleaseListTags(t *testing.T) {
	t.Parallel()
	reg := startRegistry(t)
	random, err := randomHex(6)
	if err != nil {
		t.Fatal(err)
	}
	name := "reltest" + random + "/listed"
	image := "127.0.0.1:" + reg.port + "/" + name
	tags := []string{"c0ffee1", "v2030.1.1", "v2030.1.2-rc.1", "v2030.1.2", "latest"}
	for _, tag := range tags {
		makeImage(t, image+":"+tag, "list-"+tag)
		mustDocker(t, "push", image+":"+tag)
	}
	want := slices.Clone(tags)
	slices.Sort(want)

	parsed, ok := registry.ParseImage(image)
	if !ok {
		t.Fatalf("%s is not taken for an image", image)
	}
	got, err := registry.Tags(t.Context(), parsed, 2, registry.Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("tags listed %v; want %v", got, want)
	}
}
