package deployscripts_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests are of what a deploy does with SITE_DNS_RECORD,
// SITE_DNS_ZONE and the label it takes from SITE_HOST, and of the repository's
// other files for Caddy.

const (
	recordName = "SITE_DNS_RECORD"
	zoneName   = "SITE_DNS_ZONE"
	hostName   = "SITE_HOST"
)

// withDNS returns the example with the record and zone lines replaced, and
// SITE_HOST too unless host is empty. A record or zone of "-" leaves its line
// out.
func withDNS(example, record, zone, host string) string {
	for name, value := range map[string]string{recordName: record, zoneName: zone} {
		line := name + "=" + value
		if value == "-" {
			line = ""
		}
		example = withLine(example, name, line)
	}
	if host != "" {
		example = withLine(example, hostName, hostName+"="+host)
	}
	return example
}

// realDNSStage is a stage for a deploy of the public environment "check"
// holding the real dynamic DNS files of the repository, with these values
// stored, SITE_HOST being host unless that is empty.
func realDNSStage(t *testing.T, record, zone, host string) *stage {
	t.Helper()
	st := deployStage(t, "check")
	useRealDNSFiles(t, st)
	st.eng.addConfig(valuesConfig("check"), withDNS(st.example(), record, zone, host))
	return st
}

// useRealDNSFiles puts the repository's two dynamic DNS files in the stage.
func useRealDNSFiles(t *testing.T, st *stage) {
	t.Helper()
	for _, name := range []string{"dynamic-dns.dynamic", "dynamic-dns.manual"} {
		st.write("deploy/"+name, readFile(t, filepath.Join("..", "..", "deploy", name)), 0o644)
	}
}

// codeLines are the lines of a Caddyfile that are not comments.
func codeLines(body string) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			out = append(out, line)
		}
	}
	return out
}

// wantCommentAlone fails unless body holds at least one line, and every line
// of it is a comment.
func wantCommentAlone(t *testing.T, body string) {
	t.Helper()
	if strings.TrimSpace(body) == "" {
		t.Errorf("the file is empty; want a comment")
	}
	if lines := codeLines(body); len(lines) != 0 {
		t.Errorf("the file holds %q besides its comment; want a comment alone", lines)
	}
}

// What the repository's files for Caddy become in the set it loads: a public
// environment's holds the dynamic DNS block with the stored zone and the label
// taken from SITE_HOST, and Strict-Transport-Security for a year; local
// staging's holds neither, but for comments.
func TestDeployWritesTheRepositorysFilesForCaddy(t *testing.T) {
	t.Parallel()
	load := func(t *testing.T, st *stage, environment string) (dns, hsts string) {
		t.Helper()
		for _, name := range []string{"hsts.public", "hsts.local"} {
			st.write("deploy/"+name, readFile(t, filepath.Join("..", "..", "deploy", name)), 0o644)
		}
		if res := st.deployRun(environment); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		set, ok := st.eng.caddyCurrent()
		if !ok {
			t.Fatal("no set was loaded")
		}
		folder := filepath.Join(st.eng.caddyVolume(), set)
		return readFile(t, filepath.Join(folder, "dynamic-dns")), readFile(t, filepath.Join(folder, "hsts"))
	}
	t.Run("public", func(t *testing.T) {
		t.Parallel()
		dns, hsts := load(t, realDNSStage(t, "dynamic", "my-site.co.uk", "play.my-site.co.uk"), "check")
		want := []string{
			"dynamic_dns {",
			"\tprovider cloudflare {file./run/secrets/cloudflare_api_token}",
			"\tdomains {",
			"\t\tmy-site.co.uk play",
			"\t}",
			"\tversions ipv4",
			"}",
		}
		if got := codeLines(dns); !slices.Equal(got, want) {
			t.Errorf("the set's dynamic-dns holds %q; want %q", got, want)
		}
		if got, want := codeLines(hsts), []string{`header Strict-Transport-Security "max-age=31536000"`}; !slices.Equal(got, want) {
			t.Errorf("the set's hsts holds %q; want %q", got, want)
		}
	})
	t.Run("local", func(t *testing.T) {
		t.Parallel()
		st := deployStage(t, "local")
		useRealDNSFiles(t, st)
		dns, hsts := load(t, st, "local")
		wantCommentAlone(t, dns)
		wantCommentAlone(t, hsts)
	})
}
