package deployscripts_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// These tests run a copy of scripts/scan-images in a temporary repository,
// with a stand-in for docker that writes Trivy's reports and a stand-in
// registry on loopback.

// siDocker records each call in $SI/calls. Asked to scan an image, it writes
// the report a test left for it, or a clean one; with a .fail file for the
// image it writes none and fails. Given an ignore file, it keeps a copy for
// the image and leaves out of the report each vulnerability whose id the file
// names. Trivy itself also holds an entry to its paths, package versions and
// date, which no test here shows: try a change of Trivy's version against a
// published image.
const siDocker = `#!/usr/bin/env bash
printf '%s\n' "$*" >>"$SI/calls"
volume= output= ignore= prev=
for a in "$@"; do
  case $prev in
    --volume) volume=${a%%:/work*} ;;
    --output) output=${a#/work/} ;;
    --ignorefile) ignore=${a#/work/} ;;
  esac
  case $a in --ignorefile=*) ignore=${a#--ignorefile=/work/} ;; esac
  prev=$a
done
case " $* " in
  *" --download-db-only "*) [ ! -e "$SI/no-db" ] || exit 1; exit 0 ;;
esac
key=$(printf '%s' "${!#}" | tr '/:@' '___')
[ -z "$ignore" ] || cp "$volume/$ignore" "$SI/$key.ignore-seen"
[ ! -e "$SI/$key.fail" ] || { echo "fake trivy: cannot scan" >&2; exit 1; }
if [ -e "$SI/$key.json" ]; then
  cp "$SI/$key.json" "$volume/$output"
else
  echo '{"SchemaVersion":2,"Results":[{"Target":"clean"}]}' >"$volume/$output"
fi
[ -n "$ignore" ] || exit 0
for id in $(sed -n 's/^  - id: *//p' "$volume/$ignore"); do
  jq --arg id "$id" 'del(.Results[]?.Vulnerabilities[]? | select(.VulnerabilityID == $id))' \
    "$volume/$output" >"$SI/$key.kept" 2>/dev/null || exit 0
  cp "$SI/$key.kept" "$volume/$output"
done
`

const siCaddy = "FROM scratch\n# the first caddy\n"

// siIgnore is the test repository's ignore file. It holds a comment, so that a
// copy that is rewritten differs from it.
const siIgnore = "# The test's ignore file,  kept as it is.\n\nvulnerabilities: []\n"

type siRepo struct {
	*repo
	t        *testing.T
	bin      string
	fake     string // the stand-in docker's folder
	gits     string // the log of git's calls to a remote
	registry *fakeRegistry
	prefix   string // the registry and the owner
}

func newSIRepo(t *testing.T) *siRepo {
	t.Helper()
	r := newRepo(t)
	base := filepath.Dir(r.dir)
	x := &siRepo{
		repo: r, t: t,
		bin:      filepath.Join(base, "bin"),
		fake:     filepath.Join(base, "fake"),
		registry: newFakeRegistry(t),
	}
	x.prefix = hostOf(x.registry.srv) + "/owner"
	if err := os.MkdirAll(x.fake, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(x.bin, "docker"), siDocker)
	if err := os.Chmod(filepath.Join(x.bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.extra = []string{"PATH=" + x.bin + ":" + os.Getenv("PATH"), "SI=" + x.fake}
	x.gits = srGitShim(t, r, x.bin, false)

	installScript(t, r.dir, "upstream")
	installScript(t, r.dir, "ask-registry")
	script := filepath.Join(r.dir, "scripts", "scan-images")
	writeFile(t, script, readFile(t, filepath.Join(repoRoot(t), "scripts", "scan-images")))
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	x.write("deploy/Dockerfile.upstream", readUpstreamList(t))
	x.write("deploy/Dockerfile.caddy", siCaddy)
	x.write("deploy/registry", x.prefix+"\n")
	x.write("deploy/trivyignore.yaml", siIgnore)
	return x
}

func (x *siRepo) write(rel, body string) {
	x.t.Helper()
	writeFile(x.t, filepath.Join(x.dir, rel), body)
}

// commitAll commits the working tree.
func (x *siRepo) commitAll() string {
	x.t.Helper()
	x.git(x.dir, "add", "-A")
	return x.commit()
}

// publish makes the registry hold the commit's backend image.
func (x *siRepo) publish(commit string) {
	x.registry.set("owner/nommie-backend:"+commit, 200)
}

// siPublished is a repository of one commit whose images are published.
func siPublished(t *testing.T) (*siRepo, []string) {
	t.Helper()
	x := newSIRepo(t)
	c := x.commitAll()
	x.publish(c)
	return x, x.images(t, c, siCaddy)
}

// images are those a scan looks at when commit's are the newest published:
// this project's own.
func (x *siRepo) images(t *testing.T, commit, caddyfile string) []string {
	t.Helper()
	return []string{
		x.prefix + "/nommie-backend:" + commit,
		x.prefix + "/nommie-frontend:" + commit,
		x.prefix + "/nommie-deployer:" + commit,
		x.prefix + "/nommie-caddy:" + hash12(caddyfile),
	}
}

func (x *siRepo) scan() result {
	return run(x.dir, x.env(), "", filepath.Join(x.dir, "scripts", "scan-images"))
}

// calls are the stand-in docker's calls, each as its arguments.
func (x *siRepo) calls() [][]string {
	body, err := os.ReadFile(filepath.Join(x.fake, "calls"))
	if err != nil {
		return nil
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		out = append(out, strings.Fields(line))
	}
	return out
}

// scans are the calls that scan an image.
func (x *siRepo) scans() [][]string {
	return slices.DeleteFunc(x.calls(), func(args []string) bool {
		return slices.Contains(args, "--download-db-only")
	})
}

// scanned are the images scanned, sorted.
func (x *siRepo) scanned() []string {
	var out []string
	for _, args := range x.scans() {
		out = append(out, args[len(args)-1])
	}
	slices.Sort(out)
	return out
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

func siKey(image string) string {
	return strings.NewReplacer("/", "_", ":", "_", "@", "_").Replace(image)
}

type siVuln struct {
	VulnerabilityID  string
	PkgName          string
	InstalledVersion string
	FixedVersion     string
	Severity         string
}

// siReport is a report as Trivy writes it, one result for each list.
func siReport(t testing.TB, results ...[]siVuln) string {
	t.Helper()
	type res struct {
		Target          string
		Vulnerabilities []siVuln `json:",omitempty"`
	}
	report := struct {
		SchemaVersion int
		Results       []res
	}{SchemaVersion: 2}
	for i, v := range results {
		report.Results = append(report.Results, res{Target: "target" + strconv.Itoa(i), Vulnerabilities: v})
	}
	body, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// leave puts a file in the stand-in docker's folder.
func (x *siRepo) leave(t testing.TB, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(x.fake, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// found leaves a report for an image.
func (x *siRepo) found(t testing.TB, image string, results ...[]siVuln) {
	t.Helper()
	x.leave(t, siKey(image)+".json", siReport(t, results...))
}

func (x *siRepo) fails(t testing.TB, image string) {
	t.Helper()
	x.leave(t, siKey(image)+".fail", "")
}

// wantFinding fails unless a line holds the finding, and the image is on that
// line or is the last of images named above it.
func wantFinding(t interface{ Errorf(string, ...any) }, out string, images []string, image string, v siVuln) {
	above := ""
	for _, line := range strings.Split(out, "\n") {
		for _, i := range images {
			if strings.Contains(line, i) {
				above = i
			}
		}
		holds := above == image
		for _, part := range []string{v.VulnerabilityID, v.PkgName, v.InstalledVersion, v.FixedVersion, v.Severity} {
			holds = holds && strings.Contains(line, part)
		}
		if holds {
			return
		}
	}
	t.Errorf("no line gives %+v of %s in:\n%s", v, image, out)
}

// flagValues are the values of a flag, given as `--flag v` or `--flag=v`.
func flagValues(args []string, flag string) []string {
	var out []string
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			out = append(out, args[i+1])
		}
		if v, ok := strings.CutPrefix(a, flag+"="); ok {
			out = append(out, v)
		}
	}
	return out
}

// Which images are scanned, this project's four and no other, and what Trivy
// is given.
func TestScanImagesScansThisProjectsImagesAlone(t *testing.T) {
	t.Parallel()
	x, images := siPublished(t)
	res := x.scan()
	wantExit(t, res, 0)
	if got := x.scanned(); !slices.Equal(got, sorted(images)) {
		t.Errorf("scanned %q, want %q", got, sorted(images))
	}
	trivy := upstreamList(t)["trivy"]
	if trivy == "" {
		t.Fatal("the list names no Trivy")
	}
	for _, args := range x.scans() {
		image := args[len(args)-1]
		if !slices.Contains(args, trivy) {
			t.Errorf("%s is not scanned by the list's Trivy: %q", image, args)
		}
		severity := flagValues(args, "--severity")
		if len(severity) != 1 || !slices.Equal(sorted(strings.Split(severity[0], ",")), []string{"CRITICAL", "HIGH"}) {
			t.Errorf("%s: severity %q, want high and critical", image, severity)
		}
		if !slices.Contains(args, "--ignore-unfixed") && !slices.Contains(args, "--ignore-unfixed=true") {
			t.Errorf("%s: not limited to what has a fix: %q", image, args)
		}
		ignore := flagValues(args, "--ignorefile")
		if image != images[siDeployer] {
			if len(ignore) != 0 {
				t.Errorf("%s: ignore file %q, want none", image, ignore)
			}
			continue
		}
		// Trivy reads expiry dates only from a file named as YAML.
		if len(ignore) != 1 || !strings.HasPrefix(ignore[0], "/work/") || !strings.HasSuffix(ignore[0], ".yaml") {
			t.Errorf("%s: ignore file %q, want one .yaml under /work", image, ignore)
			continue
		}
		if got := readFile(t, filepath.Join(x.fake, siKey(image)+".ignore-seen")); got != siIgnore {
			t.Errorf("%s: Trivy was given the ignore file %q, want the repository's %q", image, got, siIgnore)
		}
	}
	for _, args := range x.calls() {
		if strings.Contains(strings.Join(args, " "), "docker.sock") {
			t.Errorf("Trivy is given Docker's socket: %q", args)
		}
	}
}

// siDeployer is the deployer's place in images.
const siDeployer = 2

// The ignore file hides what it names in the deployer's image, and nothing in
// this project's other images. Each image holds the finding alone, so that the
// exit is that image's. The images of deploy/Dockerfile.upstream that an
// environment runs are not scanned, so what they hold is not reported.
func TestScanImagesExcusesTheDeployerAloneAndLeavesOutsideImages(t *testing.T) {
	t.Parallel()
	finding := siVuln{"CVE-2026-4000", "busybox", "1.37.0", "1.37.1", "HIGH"}
	entry := ciGood(finding.VulnerabilityID)
	entry.purls = []string{"pkg:apk/alpine/busybox@1.37.0"}
	ignore := ciFile(entry)
	for i, name := range []string{"nommie-backend", "nommie-frontend", "nommie-deployer", "nommie-caddy"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := newSIRepo(t)
			x.write("deploy/trivyignore.yaml", ignore)
			c := x.commitAll()
			x.publish(c)
			images := x.images(t, c, siCaddy)
			x.found(t, images[i], []siVuln{finding})

			res := x.scan()
			if i == siDeployer {
				wantExit(t, res, 0)
				if strings.Contains(output(res), finding.VulnerabilityID) {
					t.Errorf("the ignored finding of %s is reported:\n%s", images[i], output(res))
				}
				return
			}
			wantExit(t, res, 1)
			wantFinding(t, output(res), images, images[i], finding)
		})
	}
	for _, name := range []string{"postgres", "loki", "alloy", "prometheus", "grafana", "logcli"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x, images := siPublished(t)
			outside := upstreamList(t)[name]
			if outside == "" {
				t.Fatalf("the list names no %s", name)
			}
			x.found(t, outside, []siVuln{finding})

			res := x.scan()
			wantExit(t, res, 0)
			if got := x.scanned(); !slices.Equal(got, sorted(images)) {
				t.Errorf("scanned %q, want %q", got, sorted(images))
			}
			if strings.Contains(output(res), finding.VulnerabilityID) {
				t.Errorf("a finding of %s is reported:\n%s", outside, output(res))
			}
		})
	}
}

// Criterion 19: each finding is printed with all it holds, and the exit is 1.
func TestScanImagesPrintsEveryFinding(t *testing.T) {
	t.Parallel()
	x, images := siPublished(t)
	want := map[string][]siVuln{}
	for i, image := range images {
		n := strconv.Itoa(i)
		first := []siVuln{
			{"CVE-2026-10" + n, "openssl" + n, "3.0." + n, "3.1." + n, "HIGH"},
			// The same CVE in another package.
			{"CVE-2026-10" + n, "libssl" + n, "3.0." + n, "3.1." + n, "HIGH"},
		}
		second := []siVuln{
			// The same package at another version, in another target.
			{"CVE-2026-10" + n, "openssl" + n, "2.0." + n, "2.1." + n, "HIGH"},
			{"CVE-2026-20" + n, "stdlib" + n, "v1.2." + n, "v1.3." + n, "CRITICAL"},
		}
		x.found(t, image, first, nil, second)
		want[image] = append(slices.Clone(first), second...)
	}
	res := x.scan()
	wantExit(t, res, 1)
	for image, vulns := range want {
		for _, v := range vulns {
			wantFinding(t, output(res), images, image, v)
		}
	}
}

// Criterion 19: the exit for any outcome of each image. Every image is
// scanned, whatever happens to the others.
func TestScanImagesExitForAnyOutcome(t *testing.T) {
	t.Parallel()
	x, images := siPublished(t)
	rapid.Check(t, func(rt *rapid.T) {
		if err := os.RemoveAll(x.fake); err != nil {
			rt.Fatal(err)
		}
		if err := os.MkdirAll(x.fake, 0o755); err != nil {
			rt.Fatal(err)
		}
		want := 0
		broken := false
		var found, unscanned []string
		finding := siVuln{"CVE-2026-3000", "zlib", "1.3.0", "1.3.1", "HIGH"}
		for i, image := range images {
			switch rapid.SampledFrom([]string{"clean", "clean", "found", "fails", "garbage", "empty", "no report"}).Draw(rt, "image "+strconv.Itoa(i)) {
			case "found":
				x.found(t, image, []siVuln{finding})
				found = append(found, image)
				want = 1
			case "fails":
				x.fails(t, image)
				broken = true
				unscanned = append(unscanned, image)
			case "garbage":
				writeFile(t, filepath.Join(x.fake, siKey(image)+".json"), `{"SchemaVersion":2,"Results":[{`)
				broken = true
				unscanned = append(unscanned, image)
			case "empty":
				writeFile(t, filepath.Join(x.fake, siKey(image)+".json"), "")
				broken = true
				unscanned = append(unscanned, image)
			case "no report":
				writeFile(t, filepath.Join(x.fake, siKey(image)+".json"), "{}")
				broken = true
				unscanned = append(unscanned, image)
			}
		}
		if broken {
			want = 2
		}
		res := x.scan()
		if res.code != want {
			rt.Fatalf("exit %d, want %d; output %q", res.code, want, output(res))
		}
		if got := x.scanned(); !slices.Equal(got, sorted(images)) {
			rt.Fatalf("scanned %q, want %q", got, sorted(images))
		}
		for _, image := range found {
			wantFinding(rt, output(res), images, image, finding)
		}
		for _, image := range unscanned {
			if !strings.Contains(output(res), image) {
				rt.Fatalf("output %q does not name %s, which was not scanned", output(res), image)
			}
		}
	})
}

// A report with no results at all is a clean one.
func TestScanImagesTakesAReportWithNoResults(t *testing.T) {
	t.Parallel()
	x, images := siPublished(t)
	writeFile(t, filepath.Join(x.fake, siKey(images[0])+".json"), `{"SchemaVersion":2}`)
	wantExit(t, x.scan(), 0)
}

func TestScanImagesWithoutTrivysDatabase(t *testing.T) {
	t.Parallel()
	x, _ := siPublished(t)
	writeFile(t, filepath.Join(x.fake, "no-db"), "")
	wantExit(t, x.scan(), 2)
}

// Criterion 20: the newest commit of the first-parent history whose backend
// the registry holds, Caddy tagged by that commit's Dockerfile. Nothing is
// fetched.
func TestScanImagesPicksTheNewestPublishedCommit(t *testing.T) {
	t.Parallel()
	x := newSIRepo(t)
	x.publish(x.commitAll())
	x.write("deploy/Dockerfile.caddy", "FROM scratch\n# the second caddy\n")
	c2 := x.commitAll()
	x.publish(c2)
	// A commit with no images, which changes Caddy's file, and work not
	// committed.
	x.write("deploy/Dockerfile.caddy", "FROM scratch\n# the third caddy\n")
	x.commitAll()
	x.write("deploy/Dockerfile.caddy", "FROM scratch\n# not committed\n")

	wantExit(t, x.scan(), 0)
	want := sorted(x.images(t, c2, "FROM scratch\n# the second caddy\n"))
	if got := x.scanned(); !slices.Equal(got, want) {
		t.Errorf("scanned %q, want %q", got, want)
	}
	if asked := srRead(t, x.gits); asked != "" {
		t.Errorf("git asked a remote: %q", asked)
	}
}

func TestScanImagesFollowsTheFirstParent(t *testing.T) {
	t.Parallel()
	x := newSIRepo(t)
	// The side commit is newer than the base, so that by date alone it would
	// be listed first.
	env := x.extra
	committedAt := func(at int) {
		x.extra = append(slices.Clone(env), "GIT_COMMITTER_DATE="+strconv.Itoa(srEpoch+at)+" +0000")
	}
	committedAt(1000)
	base := x.commitAll()
	x.publish(base)
	x.git(x.dir, "checkout", "--quiet", "-b", "side")
	committedAt(2000)
	x.publish(x.commit())
	x.git(x.dir, "checkout", "--quiet", "main")
	committedAt(3000)
	x.git(x.dir, "merge", "--quiet", "--no-ff", "-m", "merge", "side")

	wantExit(t, x.scan(), 0)
	want := sorted(x.images(t, base, siCaddy))
	if got := x.scanned(); !slices.Equal(got, want) {
		t.Errorf("scanned %q, want those of the first parent %q", got, want)
	}
}

// Criterion 20: 50 commits are looked at.
func TestScanImagesLooksAtTheLast50Commits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		after int // commits with no images after the published one
		code  int
	}{
		{"the 50th", 49, 0},
		{"the 51st", 50, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			x := newSIRepo(t)
			c := x.commitAll()
			x.publish(c)
			for range tc.after {
				x.commit()
			}
			res := x.scan()
			wantExit(t, res, tc.code)
			if tc.code == 0 {
				if got, want := x.scanned(), sorted(x.images(t, c, siCaddy)); !slices.Equal(got, want) {
					t.Errorf("scanned %q, want %q", got, want)
				}
			}
		})
	}
}

// Criterion 20: an answer of denied or unknown about a commit is not taken for
// its having no image.
func TestScanImagesStopsWhenTheRegistryCannotSay(t *testing.T) {
	t.Parallel()
	for _, status := range []int{401, 403, 429, 500, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()
			x := newSIRepo(t)
			x.publish(x.commitAll())
			head := x.commit()
			x.registry.set("owner/nommie-backend:"+head, status)
			res := x.scan()
			wantExit(t, res, 2)
		})
	}
	t.Run("no registry there", func(t *testing.T) {
		t.Parallel()
		x := newSIRepo(t)
		x.publish(x.commitAll())
		x.write("deploy/registry", closedAddress(t)+"/owner\n")
		wantExit(t, x.scan(), 2)
	})
	t.Run("no commit published", func(t *testing.T) {
		t.Parallel()
		x := newSIRepo(t)
		x.commitAll()
		x.commit()
		wantExit(t, x.scan(), 2)
	})
}
