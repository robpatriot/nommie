package deploy_test

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/deployer/docker"
)

// setName is the name of a set as scripts made it: the first twelve digits of
// the hash of what `sha256sum Caddyfile dynamic-dns hsts` prints.
func setName(set map[string]string) string {
	var listed strings.Builder
	for _, name := range []string{"Caddyfile", "dynamic-dns", "hsts"} {
		fmt.Fprintf(&listed, "%x  %s\n", sha256.Sum256([]byte(set[name])), name)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(listed.String())))[:12]
}

// Criterion 20: the files of each variant, and the name of their set.
func TestCaddySet(t *testing.T) {
	files := deployFiles()
	text := func(name string) string { return string(files[name].Data) }
	dynamic := func(with string) string {
		return strings.Replace(text("dynamic-dns.dynamic"), "ZONE LABEL", with, 1)
	}
	for _, c := range []struct {
		name      string
		prepare   func(w *world)
		dns, hsts string
	}{
		{"local staging", func(w *world) { w.local(); w.services["backend"].wanted = 1 },
			text("dynamic-dns.manual"), text("hsts.local")},
		{"a record kept by hand", func(*world) {}, text("dynamic-dns.manual"), text("hsts.public")},
		{"a name in the zone", func(w *world) { w.values["SITE_DNS_RECORD"] = "dynamic" },
			dynamic("example.com nommie"), text("hsts.public")},
		{"the zone itself", func(w *world) {
			w.values["SITE_DNS_RECORD"] = "dynamic"
			w.values["SITE_HOST"] = "example.com"
		}, dynamic("example.com @"), text("hsts.public")},
	} {
		run(t, c.name, c.prepare, func(t *testing.T, w *world, err error) {
			ok(t, err)
			want := map[string]string{"Caddyfile": text("Caddyfile"), "dynamic-dns": c.dns, "hsts": c.hsts}
			if !maps.Equal(w.set, want) {
				t.Errorf("copied %q, want %q", w.set, want)
			}
			name := setName(want)
			if w.setName != name || w.current != name {
				t.Errorf("reloaded %q and current names %q, want %q", w.setName, w.current, name)
			}
		})
	}
}

// Criterion 20: what is copied, kept and removed.
func TestCaddyReload(t *testing.T) {
	files := deployFiles()
	name := setName(map[string]string{
		"Caddyfile":   string(files["Caddyfile"].Data),
		"dynamic-dns": string(files["dynamic-dns.manual"].Data),
		"hsts":        string(files["hsts.public"].Data),
	})
	refused := &docker.Error{Command: "docker exec", Code: 1, Message: "adapting config: no"}
	caddy := func(w *world) []string {
		return w.did[slices.Index(w.did, "record the deploy")+1:]
	}
	for _, c := range []struct {
		name    string
		current string
		reload  error
		want    []string
		removed []string
	}{
		{"a new set refused", "before", refused, []string{"copy the set", "reload", "remove the set"}, []string{"/etc/caddy/" + name}},
		{"the current set", name, nil, []string{"reload", "deploy publish", "ask the site"}, nil},
		{"the current set refused", name, refused, []string{"reload"}, nil},
		// What is no refusal may yet load the set.
		{"a reload with no answer", "before", errDaemon, []string{"copy the set", "reload"}, nil},
	} {
		run(t, c.name, func(w *world) {
			w.current = c.current
			if c.reload != nil {
				w.fail["reload"] = c.reload
			}
		}, func(t *testing.T, w *world, err error) {
			if (err == nil) != (c.reload == nil) {
				t.Errorf("error %v", err)
			}
			if got := caddy(w); !slices.Equal(got, c.want) {
				t.Errorf("after the record: %q, want %q", got, c.want)
			}
			if !slices.Equal(w.removed, c.removed) {
				t.Errorf("removed %q, want %q", w.removed, c.removed)
			}
			if w.current != c.current && c.reload != nil {
				t.Errorf("current names %q, want %q", w.current, c.current)
			}
		})
	}
}
