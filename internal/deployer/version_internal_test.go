package deployer

import "testing"

// The version a deploy is recorded as, from the name its container was started
// under. startedAs takes a digest off before this is asked.
func TestVersionOf(t *testing.T) {
	t.Parallel()
	const (
		at     = "registry.example/owner/nommie-deployer"
		port   = "localhost:5000/owner/nommie-deployer"
		commit = "0123456789abcdef0123456789abcdef01234567"
	)
	for image, want := range map[string]string{
		at + ":v2027.3.1":                            "v2027.3.1",
		at + ":v2027.3.1-rc.2":                       "v2027.3.1-rc.2",
		at + ":v2099.12.10":                          "v2099.12.10",
		at + ":" + commit:                            "none",
		at + ":" + commit + "-dirty-20261216T101010": "none",
		at + ":latest":                               "none",
		at + ":v2027.3":                              "none",
		at + ":v2027.3.0":                            "none",
		at:                                           "none",
		port + ":v2027.3.1":                          "v2027.3.1",
		port:                                         "none",
		port + ":" + commit:                          "none",
		"nommie-deployer:v2027.3.1":                  "v2027.3.1",
		"nommie-deployer":                            "none",
		"localhost:5000/v2027.3.1":                   "none",
		"v2027.3.1:5000/nommie:next":                 "none",
	} {
		if got := versionOf(image); got != want {
			t.Errorf("versionOf(%q) = %q; want %q", image, got, want)
		}
	}
}
