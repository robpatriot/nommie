package deployscripts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeRegistry answers HEAD requests for manifests from a table of
// "<name>:<tag>" to a status. A tag not in the table is a 404, unless the
// stand-in for docker recorded tagging it (the file tagged). A 200 carries a
// digest made from the key.
//
// It also lists an image's tags (setTags), in pages of the size asked for
// with n, in the order set, with a Link header to the next page, as GHCR
// does. failPage makes a page of the list answer with a status instead.
type fakeRegistry struct {
	srv *httptest.Server

	mu         sync.Mutex
	status     map[string]int
	tagged     string
	requests   int
	tags       map[string][]string
	pageStatus map[int]int
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{status: map[string]int{}, tags: map[string][]string{}, pageStatus: map[int]int{}}
	f.srv = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		if name, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v2/"), "/tags/list"); ok {
			f.listTags(w, r, name)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/v2/")
		name, tag, found := strings.Cut(rest, "/manifests/")
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		key := name + ":" + tag
		f.mu.Lock()
		status, set := f.status[key]
		tagged := f.tagged
		f.mu.Unlock()
		digest := digestOf(key)
		if !set {
			status = 404
			if d, ok := taggedDigest(tagged, key); ok {
				status, digest = 200, d
			}
		}
		if status == 200 {
			w.Header().Set("Docker-Content-Digest", digest)
		}
		w.WriteHeader(status)
	}))
	return f
}

// taggedDigest reads the file in which the stand-in for docker records each
// `buildx imagetools create`: "<target> <source>@<digest>" on a line.
func taggedDigest(file, key string) (string, bool) {
	if file == "" {
		return "", false
	}
	body, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(body), "\n") {
		target, source, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if _, targetKey, _ := strings.Cut(target, "/"); targetKey != key {
			continue
		}
		if _, digest, found := strings.Cut(source, "@"); found {
			return digest, true
		}
	}
	return "", false
}

func digestOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// listTags serves one page of an image's tags: those after the tag named by
// last, n of them, or all when n is not given.
func (f *fakeRegistry) listTags(w http.ResponseWriter, r *http.Request, name string) {
	f.mu.Lock()
	all, known := f.tags[name]
	all = append([]string(nil), all...)
	pageStatus := maps.Clone(f.pageStatus)
	f.mu.Unlock()
	if !known {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"errors":[{"code":"NAME_UNKNOWN"}]}`))
		return
	}
	start := 0
	if last := r.URL.Query().Get("last"); last != "" {
		start = slices.Index(all, last) + 1
	}
	n := len(all)
	if q := r.URL.Query().Get("n"); q != "" {
		if v, err := strconv.Atoi(q); err == nil && v > 0 {
			n = v
		}
	}
	page := 1
	if n > 0 {
		page = start/n + 1
	}
	if status, ok := pageStatus[page]; ok {
		w.WriteHeader(status)
		return
	}
	end := min(start+n, len(all))
	if end < len(all) {
		w.Header().Set("Link", fmt.Sprintf(`</v2/%s/tags/list?n=%d&last=%s>; rel="next"`, name, n, url.QueryEscape(all[end-1])))
	}
	body, err := json.Marshal(map[string]any{"name": name, "tags": all[start:end]})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// setTags sets the tags the registry lists for an image, by its name
// without the registry, such as owner/nommie-backend.
func (f *fakeRegistry) setTags(name string, tags ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tags[name] = append([]string(nil), tags...)
}

// failPage makes a page of every list, counted from 1, answer with a status.
func (f *fakeRegistry) failPage(page, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pageStatus[page] = status
}

func (f *fakeRegistry) set(key string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status[key] = status
}

func (f *fakeRegistry) setTagged(file string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tagged = file
}

// asked is how many requests the registry has had.
func (f *fakeRegistry) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// The fake deploy script stands for deploy/deploy: it records that it ran, and
// which files of values the folder it runs in holds.
const fakeDeploy = `#!/usr/bin/env bash
echo "deployed $1 tag=$IMAGE_TAG" >> "$DEPLOY_MARKER"
for f in "$(dirname "$0")"/*.env; do [ -e "$f" ] && echo "file of values: $f" >> "$DEPLOY_MARKER"; done
exit 0
`

// published is a repository of a public environment: its tagged commit holds
// the scripts of a deploy, a registry file that names a fake registry, and a
// fake deploy script (or the real one, with the options).
type published struct {
	*repo
	reg      *fakeRegistry
	commit   string
	keys     [4]string // in the registry: caddy, frontend, deployer, backend
	images   [4]string // as named on the host
	marker   string
	tagged   string
	github   *int
	githubMu *sync.Mutex
}

// The images of a public deploy, in the order they are brought and published:
// the backend, whose tag means the others are there, is last.
var imageNames = [4]string{"nommie-caddy", "nommie-frontend", "nommie-deployer", "nommie-backend"}

type publishedOpts struct {
	noLock     bool // the commit has no deploy/lock: older than the deployer
	realDeploy bool // the commit holds the real deploy/deploy, not a stand-in
}

func newPublished(t *testing.T, withLock bool) *published {
	t.Helper()
	return newPublishedWith(t, publishedOpts{noLock: !withLock})
}

func newPublishedWith(t *testing.T, o publishedOpts) *published {
	t.Helper()
	r := deployRepo(t)
	p := &published{repo: r, reg: newFakeRegistry(t)}
	addr := hostOf(p.reg.srv)

	installScript(t, r.dir, "pull-images")
	installScript(t, r.dir, "ask-registry")
	files := []string{"deploy-version", "check-version", "ask-registry", "registry", "Dockerfile.caddy", "deploy", "pull-images"}
	const dockerfile = "FROM scratch\n# a caddy of this test\n"
	if !o.noLock {
		installScript(t, r.dir, "lock")
		files = append(files, "lock")
	}
	written := map[string]string{
		"registry":         addr + "/owner\n",
		"Dockerfile.caddy": dockerfile,
		"deploy":           fakeDeploy,
	}
	if o.realDeploy {
		for _, name := range []string{"deploy", "order", "public.env.example", "highest-version"} {
			installScript(t, r.dir, name)
			files = append(files, name)
		}
		delete(written, "deploy")
		for _, name := range []string{"Caddyfile", "dynamic-dns.public", "dynamic-dns.local", "grafana-site.public", "grafana-site.local"} {
			written[name] = "# " + name + "\n"
			files = append(files, name)
		}
	}
	for name, body := range written {
		mode := os.FileMode(0o644)
		if name == "deploy" {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(r.dir, "deploy", name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		r.git(r.dir, "add", "deploy/"+f)
	}
	p.commit = r.commit()
	r.pushMain()
	r.tag(version, p.commit)
	r.pushTag(version)

	tags := [4]string{hash12(dockerfile), p.commit, p.commit, p.commit}
	for i, n := range imageNames {
		p.keys[i] = "owner/" + n + ":" + tags[i]
		p.images[i] = addr + "/" + p.keys[i]
	}

	out := t.TempDir()
	p.marker = filepath.Join(out, "deployed")
	p.tagged = filepath.Join(out, "tagged")
	p.reg.setTagged(p.tagged)
	p.github = new(int)
	p.githubMu = new(sync.Mutex)
	gh := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		p.githubMu.Lock()
		*p.github++
		p.githubMu.Unlock()
		w.WriteHeader(500)
	}))
	r.extra = []string{
		"DEPLOY_MARKER=" + p.marker,
		"GITHUB_API_URL=" + gh.URL,
	}
	r.eng.set("DOCKER_TAGGED", p.tagged)
	p.onHost()
	return p
}

// onHost sets which images the host holds.
func (p *published) onHost(images ...string) {
	p.eng.set("DOCKER_HAVE", strings.Join(images, " "))
}

func (p *published) allPresent() {
	for _, k := range p.keys {
		p.reg.set(k, 200)
	}
}

func (p *published) deploy() result { return deployVersion(p.repo, p.name, version) }

func (p *published) dockerCalls(verb string) []string { return p.eng.calls(verb + " ") }

func (p *published) deployed() string {
	body, err := os.ReadFile(p.marker)
	if err != nil {
		return ""
	}
	return string(body)
}

func (p *published) wantNothingDone(t *testing.T) {
	t.Helper()
	if pulls := p.dockerCalls("pull"); len(pulls) != 0 {
		t.Errorf("pulled %v; want nothing pulled", pulls)
	}
	if d := p.deployed(); d != "" {
		t.Errorf("deployed: %q; want nothing deployed", d)
	}
	wantEmptyTmp(t, p.repo)
}

// Criteria 7 and 9: every image present, an origin that is not on GitHub; the
// four images are brought in order.
func TestDeployVersionPublicPullsAndDeploys(t *testing.T) {
	t.Parallel()
	p := newPublished(t, true)
	p.allPresent()
	res := p.deploy()
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	pulls := p.dockerCalls("pull")
	if len(pulls) != len(p.images) {
		t.Fatalf("pulls %v; want one of each of %v", pulls, p.images)
	}
	for i, image := range p.images {
		if !strings.HasSuffix(pulls[i], image) {
			t.Errorf("pull %d is %q; want the pull of %s (caddy, front end, deployer, backend in order)", i, pulls[i], image)
		}
	}
	if got, want := p.deployed(), fmt.Sprintf("deployed %s tag=%s\n", p.name, p.commit); got != want {
		t.Errorf("deploy ran as %q; want %q", got, want)
	}
	if *p.github != 0 {
		t.Errorf("GitHub's API was asked %d times; want never", *p.github)
	}
	wantEmptyTmp(t, p.repo)
}

// stubDeployOfVersion stands for the clone's deploy/deploy: it records the
// version it is given.
const stubDeployOfVersion = `#!/usr/bin/env bash
echo "deployed $1 tag=$IMAGE_TAG version=${DEPLOY_VERSION-unset}" >> "$DEPLOY_MARKER"
exit 0
`

// deploy/deploy-version passes the version it deploys to the clone's
// deploy/deploy as DEPLOY_VERSION, whatever the caller's environment holds.
func TestDeployVersionPassesTheVersion(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"v2027.4.2", "v2027.4.2-rc.1", "v2030.12.10"} {
		for _, callers := range []string{"", "v2020.1.1", "unknown"} {
			t.Run(v+", caller's "+callers, func(t *testing.T) {
				p := newPublished(t, true)
				// The commit the version names holds a stand-in that reports it.
				if err := os.WriteFile(filepath.Join(p.dir, "deploy", "deploy"), []byte(stubDeployOfVersion), 0o755); err != nil {
					t.Fatal(err)
				}
				p.git(p.dir, "add", "deploy/deploy")
				commit := p.repo.commit()
				p.pushMain()
				p.tag(v, commit)
				p.pushTag(v)
				addr := hostOf(p.reg.srv)
				var images []string
				for _, name := range imageNames {
					tag := commit
					if name == "nommie-caddy" {
						tag = hash12("FROM scratch\n# a caddy of this test\n")
					}
					key := "owner/" + name + ":" + tag
					p.reg.set(key, 200)
					images = append(images, addr+"/"+key)
				}
				p.onHost(images...)
				if callers != "" {
					p.extra = append(p.extra, "DEPLOY_VERSION="+callers)
				}
				res := deployVersion(p.repo, p.name, v)
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if got, want := p.deployed(), fmt.Sprintf("deployed %s tag=%s version=%s\n", p.name, commit, v); got != want {
					t.Errorf("deploy ran as %q; want %q", got, want)
				}
			})
		}
	}
}

// Criterion 27: no file of values is needed or linked into the clone.
func TestDeployVersionLinksNoFileOfValues(t *testing.T) {
	t.Parallel()
	p := newPublished(t, true)
	p.allPresent()
	if err := os.WriteFile(filepath.Join(p.dir, "deploy", p.name+".env"), []byte("SITE_HOST=from-a-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := p.deploy(); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got, want := p.deployed(), fmt.Sprintf("deployed %s tag=%s\n", p.name, p.commit); got != want {
		t.Errorf("deploy ran as %q, want %q: a file of values reached the clone", got, want)
	}
}

// Criterion 7.
func TestDeployVersionPublicRefusesAnImageAbsentOrDenied(t *testing.T) {
	t.Parallel()
	type refusal struct {
		status int
		words  []string
	}
	refusals := map[string]refusal{
		"absent": {404, []string{"finished", "failed", "documents"}},
		"denied": {403, []string{"private"}},
		"401":    {401, []string{"private"}},
	}
	for i, name := range imageNames {
		for kind, ref := range refusals {
			// Another of the images may be present, or unknown.
			for _, other := range []int{200, 500} {
				t.Run(fmt.Sprintf("%s %s, others %d", name, kind, other), func(t *testing.T) {
					p := newPublished(t, true)
					p.allPresent()
					p.reg.set(p.keys[i], ref.status)
					p.reg.set(p.keys[(i+1)%4], other)
					p.onHost(p.images[:]...)
					res := p.deploy()
					wantRefusal(t, res, 1, name)
					for _, w := range ref.words {
						if !strings.Contains(res.stderr, w) {
							t.Errorf("stderr %q does not mention %q", res.stderr, w)
						}
					}
					p.wantNothingDone(t)
				})
			}
		}
	}
}

// Criterion 7: the deploy goes on with the images on the host when the
// registry cannot say or Docker cannot pull.
func TestDeployVersionPublicRegistryCannotBeReached(t *testing.T) {
	t.Parallel()
	for mode, setup := range map[string]func(p *published){
		"no connection": func(p *published) { p.reg.srv.Close() },
		"answers 500":   func(p *published) { p.allPresentWith(500) },
		"answers 429":   func(p *published) { p.allPresentWith(429) },
	} {
		for mask := range 16 {
			t.Run(fmt.Sprintf("%s, host holds %04b", mode, mask), func(t *testing.T) {
				p := newPublished(t, true)
				setup(p)
				var have, missing []string
				for i, image := range p.images {
					if mask&(1<<i) != 0 {
						have = append(have, image)
					} else {
						missing = append(missing, image)
					}
				}
				p.onHost(have...)
				res := p.deploy()
				if len(missing) == 0 {
					if res.code != 0 {
						t.Fatalf("exit %d, stderr %q; want 0 with every image on the host", res.code, res.stderr)
					}
					if p.deployed() == "" {
						t.Error("nothing was deployed")
					}
					return
				}
				wantRefusal(t, res, 1, missing...)
				if d := p.deployed(); d != "" {
					t.Errorf("deployed %q; want nothing", d)
				}
				wantEmptyTmp(t, p.repo)
			})
		}
	}
	t.Run("the registry has the images but Docker cannot pull", func(t *testing.T) {
		p := newPublished(t, true)
		p.allPresent()
		p.onHost(p.images[:]...)
		p.eng.set("DOCKER_PULL_FAIL", "1")
		if res := p.deploy(); res.code != 0 {
			t.Errorf("every image on the host: exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		p.onHost(p.images[:3]...)
		wantRefusal(t, p.deploy(), 1, p.images[3])
	})
}

func (p *published) allPresentWith(status int) {
	for _, k := range p.keys {
		p.reg.set(k, status)
	}
}

// GitHub's API is never asked and the old flag is unknown.
func TestDeployVersionPublicIgnoresTheOldGate(t *testing.T) {
	t.Parallel()
	p := newPublished(t, true)
	p.allPresent()
	for _, args := range [][]string{
		{"--ci-unreachable", p.name, version},
		{p.name, version, "--ci-unreachable"},
	} {
		wantRefusal(t, deployVersion(p.repo, args...), 2, "--ci-unreachable")
	}
	p.wantNothingDone(t)
	if *p.github != 0 {
		t.Errorf("GitHub's API was asked %d times; want never", *p.github)
	}
}

// Criterion 27: a version whose commit has no deploy/lock is older than the
// deployer, and is refused for a public environment and for local alike.
func TestDeployVersionRefusesACommitWithoutLock(t *testing.T) {
	t.Parallel()
	for _, environment := range []string{"public", "local"} {
		t.Run(environment, func(t *testing.T) {
			p := newPublished(t, false)
			p.allPresent()
			p.onHost(p.images[:]...)
			name := p.name
			if environment == "local" {
				name = "local"
			}
			wantRefusal(t, deployVersion(p.repo, name, version), 1, "older")
			p.wantNothingDone(t)
		})
	}
}

// Criteria 19 and 27: a deploy by deploy-version is refused while another deploy
// to the environment runs, by the lock of the swarm.
func TestDeployVersionIsRefusedWhileTheEnvironmentIsLocked(t *testing.T) {
	t.Parallel()
	p := newPublishedWith(t, publishedOpts{realDeploy: true})
	p.allPresent()
	p.onHost(p.images[:]...)
	p.eng.set("DOCKER_FAIL", "stack:config")
	held := run(p.dir, p.env(), "", p.dir+"/deploy/lock", "take", p.name, "another deploy")
	if held.code != 0 {
		t.Fatalf("taking the lock: exit %d, stderr %q", held.code, held.stderr)
	}
	lock := fmt.Sprintf(lockOf, p.name)
	id := p.eng.configID(lock)
	res := p.deploy()
	wantRefusal(t, res, 1, "busy", "deploy/lock clear "+p.name, "unlock "+p.name)
	if got := p.eng.configID(lock); got != id {
		t.Errorf("the lock is now %s, was %s: a refused deploy changed it", got, id)
	}
	if calls := p.eng.calls("stack"); len(calls) != 0 {
		t.Errorf("a refused deploy ran %v", calls)
	}
	wantEmptyTmp(t, p.repo)
}
