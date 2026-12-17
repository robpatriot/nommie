package deployscripts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeRegistry answers HEAD requests for manifests from a table of
// "<name>:<tag>" to a status. A tag not in the table is a 404. A 200 carries
// a digest made from the key.
type fakeRegistry struct {
	srv *httptest.Server

	mu     sync.Mutex
	status map[string]int
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{status: map[string]int{}}
	f.srv = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/v2/")
		name, tag, found := strings.Cut(rest, "/manifests/")
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		key := name + ":" + tag
		f.mu.Lock()
		status, set := f.status[key]
		f.mu.Unlock()
		if !set {
			status = 404
		}
		if status == 200 {
			w.Header().Set("Docker-Content-Digest", digestOf(key))
		}
		w.WriteHeader(status)
	}))
	return f
}

func digestOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (f *fakeRegistry) set(key string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status[key] = status
}

// A fake docker records its arguments and answers from the environment, so
// that no test needs Docker: `image inspect` succeeds for the images named in
// DOCKER_HAVE, and `pull` fails when DOCKER_PULL_FAIL is 1.
const fakeDocker = `#!/usr/bin/env bash
echo "$*" >> "$DOCKER_LOG"
if [ "${1:-}" = image ] && [ "${2:-}" = inspect ]; then
  for have in $DOCKER_HAVE; do
    [ "$have" = "${3:-}" ] && exit 0
  done
  exit 1
fi
if [ "${1:-}" = pull ] && [ "${DOCKER_PULL_FAIL:-}" = 1 ]; then
  exit 1
fi
exit 0
`

// The fake deploy script stands for deploy/deploy: it records that it ran.
const fakeDeploy = `#!/usr/bin/env bash
echo "deployed $1 tag=$IMAGE_TAG" >> "$DEPLOY_MARKER"
`

// published is a repository of a public environment: its tagged commit holds
// the scripts of a deploy, a registry file that names a fake registry, and a
// fake deploy script.
type published struct {
	*repo
	reg       *fakeRegistry
	commit    string
	keys      [3]string // in the registry: caddy, frontend, backend
	images    [3]string // as named on the host
	dockerLog string
	marker    string
	github    *int
	githubMu  *sync.Mutex
}

var imageNames = [3]string{"nommie-caddy", "nommie-frontend", "nommie-backend"}

func newPublished(t *testing.T, withPull bool) *published {
	t.Helper()
	r := deployRepo(t)
	p := &published{repo: r, reg: newFakeRegistry(t)}
	addr := hostOf(p.reg.srv)

	if withPull {
		installScript(t, r.dir, "pull-images")
	}
	installScript(t, r.dir, "ask-registry")
	const dockerfile = "FROM scratch\n# a caddy of this test\n"
	for name, body := range map[string]string{
		"registry":         addr + "/owner\n",
		"Dockerfile.caddy": dockerfile,
		"deploy":           fakeDeploy,
	} {
		mode := os.FileMode(0o644)
		if name == "deploy" {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(r.dir, "deploy", name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{"deploy-version", "check-version", "ask-registry", "registry", "Dockerfile.caddy", "deploy"}
	if withPull {
		files = append(files, "pull-images")
	}
	for _, f := range files {
		r.git(r.dir, "add", "deploy/"+f)
	}
	p.commit = r.commit()
	r.pushMain()
	r.tag(version, p.commit)
	r.pushTag(version)

	sum := sha256.Sum256([]byte(dockerfile))
	caddyTag := hex.EncodeToString(sum[:])[:12]
	tags := [3]string{caddyTag, p.commit, p.commit}
	for i, n := range imageNames {
		p.keys[i] = "owner/" + n + ":" + tags[i]
		p.images[i] = addr + "/" + p.keys[i]
	}

	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	p.dockerLog = filepath.Join(out, "docker.log")
	p.marker = filepath.Join(out, "deployed")
	p.github = new(int)
	p.githubMu = new(sync.Mutex)
	gh := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		p.githubMu.Lock()
		*p.github++
		p.githubMu.Unlock()
		w.WriteHeader(500)
	}))
	r.extra = []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"DOCKER_LOG=" + p.dockerLog,
		"DEPLOY_MARKER=" + p.marker,
		"GITHUB_API_URL=" + gh.URL,
	}
	p.onHost()
	return p
}

// onHost sets which images the host holds.
func (p *published) onHost(images ...string) {
	p.extra = append(p.extra[:4:4], "DOCKER_HAVE="+strings.Join(images, " "))
}

func (p *published) allPresent() {
	for _, k := range p.keys {
		p.reg.set(k, 200)
	}
}

func (p *published) deploy() result { return deployVersion(p.repo, p.name, version) }

func (p *published) dockerCalls(verb string) []string {
	body, err := os.ReadFile(p.dockerLog)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, verb+" ") {
			out = append(out, line)
		}
	}
	return out
}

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

// Criteria 4 and 6: every image present, an origin that is not on GitHub.
func TestDeployVersionPublicPullsAndDeploys(t *testing.T) {
	p := newPublished(t, true)
	p.allPresent()
	res := p.deploy()
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	pulls := strings.Join(p.dockerCalls("pull"), "\n")
	for _, image := range p.images {
		if !strings.Contains(pulls, image) {
			t.Errorf("%s not pulled; docker pull calls:\n%s", image, pulls)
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

// Criterion 4.
func TestDeployVersionPublicRefusesAnImageAbsentOrDenied(t *testing.T) {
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
			// Each of the other two images may be present, or unknown.
			for _, other := range []int{200, 500} {
				t.Run(fmt.Sprintf("%s %s, others %d", name, kind, other), func(t *testing.T) {
					p := newPublished(t, true)
					p.allPresent()
					p.reg.set(p.keys[i], ref.status)
					// One of the other two answers as given, the last present.
					p.reg.set(p.keys[(i+1)%3], other)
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

// Criterion 5, and the decision that follows it: the deploy goes on with the
// images on the host when the registry cannot say or Docker cannot pull.
func TestDeployVersionPublicRegistryCannotBeReached(t *testing.T) {
	for mode, setup := range map[string]func(p *published){
		"no connection": func(p *published) { p.reg.srv.Close() },
		"answers 500":   func(p *published) { p.allPresentWith(500) },
		"answers 429":   func(p *published) { p.allPresentWith(429) },
	} {
		for mask := range 8 {
			t.Run(fmt.Sprintf("%s, host holds %03b", mode, mask), func(t *testing.T) {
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
		p.extra = append(p.extra, "DOCKER_PULL_FAIL=1")
		if res := p.deploy(); res.code != 0 {
			t.Errorf("every image on the host: exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		p.onHost(p.images[:2]...)
		p.extra = append(p.extra, "DOCKER_PULL_FAIL=1")
		wantRefusal(t, p.deploy(), 1, p.images[2])
	})
}

func (p *published) allPresentWith(status int) {
	for _, k := range p.keys {
		p.reg.set(k, status)
	}
}

// Criterion 6: GitHub's API is never asked and the old flag is unknown.
func TestDeployVersionPublicIgnoresTheOldGate(t *testing.T) {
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

// Criterion 7.
func TestDeployVersionPublicRefusesACommitWithoutPullImages(t *testing.T) {
	p := newPublished(t, false)
	p.allPresent()
	p.onHost(p.images[:]...)
	wantRefusal(t, p.deploy(), 1, "older")
	p.wantNothingDone(t)
}
