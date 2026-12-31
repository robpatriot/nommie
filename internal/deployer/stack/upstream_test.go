package stack_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/deployer/stack"
)

func TestUpstream(t *testing.T) {
	t.Parallel()
	const list = "# FROM commented:1 AS loki\n" +
		"#FROM commented:2 AS alloy\n" +
		"\n" +
		"FROM grafana/loki:3@sha256:abc AS loki\n" +
		"FROM postgres:18@sha256:def AS postgres\n"
	for name, want := range map[string]string{
		"loki": "grafana/loki:3@sha256:abc", "postgres": "postgres:18@sha256:def",
		// An unknown name, one only a comment gives, the start of a name, and
		// words of the list that are not names.
		"nginx": "", "alloy": "", "lok": "", "AS": "", "grafana/loki": "",
	} {
		if got, found := stack.Upstream(list, name); got != want || found != (want != "") {
			t.Errorf("Upstream of %q = %q, %v; want %q", name, got, found, want)
		}
	}
}
