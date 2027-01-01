package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// dockerWithData goes before the stand-in docker on PATH. It adds what the
// stand-in does not keep: volumes, secrets that exist once made, so that a
// removal of either can be seen, an active swarm, and the variables a
// `docker run` gives its container. Every other call goes on to the stand-in.
const dockerWithData = `#!/bin/bash
data=$STAGING_DATA
logged() { echo "$*" >> "$DOCKER_LOG"; }
case "${1:-} ${2:-}" in
  "info --format") logged "$@"; echo active ;;
  "volume ls") logged "$@"; for f in "$data"/volumes/*; do [ ! -f "$f" ] || basename "$f"; done ;;
  "volume rm") logged "$@"; shift 2; for n in "$@"; do rm "$data/volumes/$n" || exit 1; done ;;
  "secret inspect") logged "$@"; [ -f "$data/secrets/$3" ] ;;
  "secret create") logged "$@"; cat > "$data/secrets/$3" ;;
  "secret rm") logged "$@"; shift 2; for n in "$@"; do rm "$data/secrets/$n" || exit 1; done ;;
  *)
    if [ "${1:-}" = run ]; then
      prev=
      for a in "$@"; do
        if [ "$prev" = -e ] || [ "$prev" = --env ]; then
          case $a in
            *=*) echo "$a" ;;
            *) [ -z "${!a+set}" ] || echo "$a=${!a}" ;;
          esac
        fi
        prev=$a
      done >> "$data/container-env"
    fi
    exec "$STAND_IN_DOCKER" "$@"
    ;;
esac
`

var (
	localVolumes = []string{"nommie-local_postgres-data"}
	localSecrets = []string{
		"nommie-local_cloudflare_api_token",
		"nommie-local_database_owner_password",
		"nommie-local_database_password",
		"nommie-local_google_client_secret",
	}
)

// stagingStage is a stage that holds scripts/staging, with dockerWithData.
type stagingStage struct {
	*stage
	data  string
	extra []string
}

func newStagingStage(t *testing.T) *stagingStage {
	t.Helper()
	st := &stagingStage{stage: downStage(t)}
	installFromScripts(t, st.root, "staging")
	st.data = filepath.Join(st.root, "data")
	for _, dir := range []string{"volumes", "secrets"} {
		if err := os.MkdirAll(filepath.Join(st.data, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st.write("wrapper/docker", dockerWithData, 0o755)
	st.extra = []string{
		"PATH=" + filepath.Join(st.root, "wrapper") + ":" + st.eng.bin + ":" + os.Getenv("PATH"),
		"STAGING_DATA=" + st.data,
		"STAND_IN_DOCKER=" + filepath.Join(st.eng.bin, "docker"),
	}
	return st
}

func (st *stagingStage) staging(command string, extra ...string) result {
	st.tb.Helper()
	return st.runScripts(append(slices.Clone(st.extra), extra...), "staging", command)
}

// keepData puts in the swarm what a deploy of local staging leaves behind the
// stacks: its data, its secrets, the record and the name of the deployer.
func (st *stagingStage) keepData() {
	st.tb.Helper()
	for _, name := range localVolumes {
		st.write("data/volumes/"+name, "", 0o644)
	}
	for _, name := range localSecrets {
		st.write("data/secrets/"+name, "", 0o644)
	}
	st.eng.addConfig("nommie-local_deployed", "2027-01-01T00:00:00Z none abc\n")
}

func (st *stagingStage) kept(kind string) []string {
	st.tb.Helper()
	entries, err := os.ReadDir(filepath.Join(st.data, kind))
	if err != nil {
		st.tb.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

func (st *stagingStage) wantDataKept(t *testing.T) {
	t.Helper()
	if got := st.kept("volumes"); !slices.Equal(got, localVolumes) {
		t.Errorf("volumes kept %v; want %v", got, localVolumes)
	}
	if got := st.kept("secrets"); !slices.Equal(got, localSecrets) {
		t.Errorf("secrets kept %v; want %v", got, localSecrets)
	}
	if _, ok := st.eng.config("nommie-local_deployed"); !ok {
		t.Error("the record of the last deploy is gone")
	}
}

// buildsTag stands in for scripts/build-images: the tag it built is the last
// line of its standard output.
func (st *stagingStage) buildsTag(tag string) {
	st.tb.Helper()
	st.write("scripts/build-images", "#!/bin/bash\necho building\necho 'built nommie-deployer:other'\necho "+tag+"\n", 0o755)
}

// containerEnv is the value the run container was given for a variable.
func (st *stagingStage) containerEnv(name string) (string, bool) {
	body, err := os.ReadFile(filepath.Join(st.data, "container-env"))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(body), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k == name {
			return v, true
		}
	}
	return "", false
}

// Criteria 1 and 2: up deploys by the image its own build made, pulls nothing,
// and passes BACKEND_REPLICAS on.
func TestStagingUpRunsTheImageItBuilt(t *testing.T) {
	t.Parallel()
	st := newStagingStage(t)
	st.buildsTag("built123")
	st.eng.set("DOCKER_HAVE", "nommie-deployer:local nommie-deployer:older nommie-deployer:built123")
	res := st.staging("up", "BACKEND_REPLICAS=3")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	// What the failing deploy's test must not find.
	if !strings.Contains(res.stdout+res.stderr, "https://localhost:8443") {
		t.Errorf("output %q does not say where the site is up", res.stdout+res.stderr)
	}
	runs := st.eng.calls("run ")
	if len(runs) != 1 || !strings.HasSuffix(runs[0], " nommie-deployer:built123 up local") {
		t.Fatalf("containers run %q; want nommie-deployer:built123 up local alone", runs)
	}
	if !strings.Contains(runs[0], "--pull never") && !strings.Contains(runs[0], "--pull=never") {
		t.Errorf("%q may pull", runs[0])
	}
	if pulls := st.eng.calls("pull "); len(pulls) != 0 {
		t.Errorf("up ran %v", pulls)
	}
	if got, passed := st.containerEnv("BACKEND_REPLICAS"); got != "3" {
		t.Errorf("the deploy got BACKEND_REPLICAS %q (passed %v); want 3", got, passed)
	}
}

// Criterion 3: a deploy that fails is not reported as up.
func TestStagingUpFailsWhenTheDeployFails(t *testing.T) {
	t.Parallel()
	st := newStagingStage(t)
	st.buildsTag("built123")
	st.eng.set("DOCKER_FAIL", "run:--rm")
	res := st.staging("up")
	if res.code == 0 {
		t.Errorf("exit 0; want another code")
	}
	if len(st.eng.calls("run ")) != 1 {
		t.Fatalf("the deploy was never run: %v, stderr %q", st.eng.calls(""), res.stderr)
	}
	if strings.Contains(res.stdout+res.stderr, "https://localhost:8443") {
		t.Errorf("output %q says the site is up", res.stdout+res.stderr)
	}
}

// A stack of local staging with no image to take it down stops a reset before
// anything is removed.
func TestStagingTakeDownWithStacksAndNoImage(t *testing.T) {
	t.Parallel()
	st := newStagingStage(t)
	st.keepData()
	st.eng.addStack("nommie-local")
	res := st.staging("reset")
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if !strings.Contains(res.stderr, "scripts/build-images --allow-dirty") {
		t.Errorf("stderr %q does not say how to get an image", res.stderr)
	}
	if got := st.eng.stacks(); !slices.Equal(got, []string{"nommie-local"}) {
		t.Errorf("stacks left %v; want nommie-local", got)
	}
	st.wantDataKept(t)
	st.wantNoLock(t, "local")
}

// Reset stops at a take-down that fails, and removes no data.
func TestStagingResetStopsWhenTheTakeDownFails(t *testing.T) {
	t.Parallel()
	st := newStagingStage(t)
	st.keepData()
	for _, name := range threeStacks("local") {
		st.eng.addStack(name)
	}
	st.eng.set("DOCKER_HAVE", "nommie-deployer:local")
	st.eng.setImageName("nommie-deployer:local", "nommie-deployer:abc")
	st.eng.set("DOCKER_FAIL", "stack:rm")
	res := st.staging("reset")
	if res.code == 0 {
		t.Errorf("exit 0, stderr %q; want another code", res.stderr)
	}
	if len(st.eng.calls("run ")) != 1 {
		t.Fatalf("the take-down was never run: %v", st.eng.calls(""))
	}
	st.wantDataKept(t)
	if _, ok := st.eng.imageName("nommie-deployer:local"); !ok {
		t.Error("reset removed the name nommie-deployer:local")
	}
	st.wantNoLock(t, "local")
}
