package deployscripts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// statefulDocker stands for the docker command. It records every call in
// DOCKER_LOG and keeps a swarm's configs and services as files under
// DOCKER_STATE, so that the scripts' use of configs (the lock and the values)
// can be run for real. It answers the questions deploy/deploy asks with fixed,
// healthy answers, and is set through the environment:
//
//	DOCKER_HAVE          images on the host, space separated; `image inspect`
//	                     succeeds for these alone
//	DOCKER_TIMES         image=commit-time pairs, the label nommie.commit-time
//	DOCKER_RUNNING_IMAGE the image the backend service runs now, if any
//	DOCKER_NETWORK_UP    1 when the stack's network exists
//	DOCKER_PULL_FAIL     1 makes `pull` fail
//	DOCKER_FAIL          verb:noun pairs whose commands fail, such as stack:deploy
//	DOCKER_NO_SWARM      set: every config command answers as with no swarm
//	DOCKER_ASK_SITE_BLOCK 1: the last check's container runs until removed
//	DOCKER_ASK_SITE_EXIT the exit code of the last check's container
//	DOCKER_TAGGED        a file that records each `buildx imagetools create`
const statefulDocker = `#!/usr/bin/env bash
echo "$*" >> "$DOCKER_LOG"
state=$DOCKER_STATE
verb=${1:-} noun=${2:-}

# The stack's rendering is where a test reads the environment the deploy made.
if [ "$verb $noun" = "stack config" ]; then env > "$state/config-env"; fi
for forced in ${DOCKER_FAIL:-}; do
  if [ "$forced" = "$verb:$noun" ]; then echo "fake docker: $verb $noun fails" >&2; exit 1; fi
done

no_swarm() {
  [ -n "${DOCKER_NO_SWARM:-}" ] || return 0
  echo 'Error response from daemon: This node is not a swarm manager. Use "docker swarm init" or "docker swarm join" to connect this node to swarm and try again.' >&2
  exit 1
}

format_arg() {
  local prev= a
  for a in "$@"; do
    if [ "$prev" = --format ]; then printf '%s' "$a"; return; fi
    prev=$a
  done
}

# config_find NAME-OR-ID prints the name of the config that has either.
config_find() {
  local d
  for d in "$state"/configs/*/; do
    [ -f "$d/id" ] || continue
    if [ "$(basename "$d")" = "$1" ] || [ "$(cat "$d/id")" = "$1" ]; then
      basename "$d"
      return 0
    fi
  done
  return 1
}

case "$verb $noun" in
  "config create")
    no_swarm
    name=$3
    mkdir -p "$state/configs"
    if ! mkdir "$state/configs/$name" 2>/dev/null; then
      echo "Error response from daemon: rpc error: code = AlreadyExists desc = config $name already exists" >&2
      exit 1
    fi
    if [ "$4" = - ]; then
      cat > "$state/configs/$name/data"
    elif ! cp "$4" "$state/configs/$name/data"; then
      rm -rf "$state/configs/$name"
      exit 1
    fi
    id=cfg$RANDOM$RANDOM$RANDOM
    echo "$id" > "$state/configs/$name/id"
    echo "$id"
    ;;
  "config inspect")
    no_swarm
    name=$(config_find "$3") || { echo "Status: Error: no such config: $3, Code: 1" >&2; exit 1; }
    case $(format_arg "$@") in
      *Spec.Data*) printf '"%s"\n' "$(base64 -w0 < "$state/configs/$name/data")" ;;
      *Spec.Name*) echo "$name" ;;
      *) echo "fake docker: format not supported" >&2; exit 1 ;;
    esac
    ;;
  "config ls")
    no_swarm
    filter=
    prev=
    for a in "$@"; do
      if [ "$prev" = --filter ]; then filter=${a#name=}; fi
      prev=$a
    done
    for d in "$state"/configs/*/; do
      [ -f "$d/id" ] || continue
      n=$(basename "$d")
      case $n in "$filter"*) echo "$n" ;; esac
    done
    ;;
  "config rm")
    no_swarm
    name=$(config_find "$3") || { echo "Error response from daemon: config $3 not found" >&2; exit 1; }
    rm -rf "$state/configs/$name"
    echo "$3"
    ;;
  "service inspect")
    name=$3
    case $(format_arg "$@") in
      *ContainerSpec.Image*)
        case $name in
          *_backend) [ -n "${DOCKER_RUNNING_IMAGE:-}" ] || exit 1; echo "$DOCKER_RUNNING_IMAGE" ;;
          *) exit 1 ;;
        esac
        ;;
      *ContainerSpec.Env*) echo "SITE_ADDRESS=https://localhost:8443"; echo ;;
      *JobStatus*) echo 1 ;;
      *Replicated.Replicas*) echo 1 ;;
      *UpdateStatus*) echo ;;
      '') [ -e "$state/services/$name" ] || { echo "Status: Error: no such service: $name, Code: 1" >&2; exit 1; } ;;
      *) echo "fake docker: format not supported" >&2; exit 1 ;;
    esac
    ;;
  "service update")
    name=${!#}
    [ -e "$state/services/$name" ] || { echo "Error: no such service: $name" >&2; exit 1; }
    prev=
    for a in "$@"; do
      if [ "$prev" = --label-add ]; then echo "$a" >> "$state/services/$name.labels"; fi
      prev=$a
    done
    ;;
  "service ls")
    filter=
    prev=
    for a in "$@"; do
      if [ "$prev" = --filter ]; then filter=${a#name=}; fi
      prev=$a
    done
    echo "$filter 1/1"
    ;;
  "service ps") echo task1 ;;
  "stack services") echo "${3}_backend" ;;
  "stack ls" | "stack rm" | "stack deploy" | "stack config" | "volume ls") ;;
  "secret inspect") exit 1 ;;
  "network inspect") [ "${DOCKER_NETWORK_UP:-}" = 1 ] || exit 1 ;;
  "info --format") echo "2026-01-01T00:01:00Z" ;;
  "inspect --type") echo 'running "2026-01-01T00:00:00Z"' ;;
  inspect\ *) echo "1 complete" ;;
  "image inspect")
    for have in ${DOCKER_HAVE:-}; do
      if [ "$have" = "$3" ]; then
        case $(format_arg "$@") in
          *commit-time*)
            time=
            for entry in ${DOCKER_TIMES:-}; do
              if [ "${entry%%=*}" = "$3" ]; then time=${entry#*=}; fi
            done
            echo "$time"
            ;;
        esac
        exit 0
      fi
    done
    exit 1
    ;;
  pull\ *) [ "${DOCKER_PULL_FAIL:-}" != 1 ] || exit 1 ;;
  "buildx imagetools")
    if [ -n "${DOCKER_TAGGED:-}" ]; then
      target= prev=
      for a in "$@"; do
        if [ "$prev" = --tag ]; then target=$a; fi
        prev=$a
      done
      echo "$target ${!#}" >> "$DOCKER_TAGGED"
    fi
    ;;
  run\ *)
    case " $* " in
      *" ask-site "*)
        echo "ASK-SITE-RUNNING"
        name= prev=
        for a in "$@"; do
          if [ "$prev" = --name ]; then name=$a; fi
          prev=$a
        done
        if [ "${DOCKER_ASK_SITE_BLOCK:-}" = 1 ]; then
          echo $$ > "$state/ask.$name.pid"
          exec sleep 60
        fi
        exit "${DOCKER_ASK_SITE_EXIT:-0}"
        ;;
    esac
    ;;
  rm\ *)
    pidfile=$state/ask.${!#}.pid
    if [ -f "$pidfile" ]; then
      kill "$(cat "$pidfile")" 2>/dev/null || true
      rm -f "$pidfile"
    fi
    ;;
esac
exit 0
`

// engine is a temporary place for statefulDocker: the stand-in command on
// PATH, the swarm it keeps and the log of its calls.
type engine struct {
	tb    testing.TB
	bin   string
	state string
	log   string
	vars  map[string]string
}

func newEngine(tb testing.TB) *engine {
	tb.Helper()
	e := &engine{tb: tb, bin: tb.TempDir(), vars: map[string]string{"DOCKER_NETWORK_UP": "1"}}
	if err := os.WriteFile(filepath.Join(e.bin, "docker"), []byte(statefulDocker), 0o755); err != nil {
		tb.Fatal(err)
	}
	e.fresh()
	return e
}

// fresh empties the swarm and the log, and forgets every setting.
func (e *engine) fresh() {
	e.tb.Helper()
	root := e.tb.TempDir()
	e.state = filepath.Join(root, "state")
	e.log = filepath.Join(root, "docker.log")
	if err := os.MkdirAll(e.state, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	e.vars = map[string]string{"DOCKER_NETWORK_UP": "1"}
}

func (e *engine) set(key, value string) { e.vars[key] = value }

func (e *engine) env() []string {
	out := []string{
		"PATH=" + e.bin + ":" + os.Getenv("PATH"),
		"DOCKER_LOG=" + e.log,
		"DOCKER_STATE=" + e.state,
	}
	keys := make([]string, 0, len(e.vars))
	for k := range e.vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+e.vars[k])
	}
	return out
}

// calls lists the logged docker commands that begin with prefix.
func (e *engine) calls(prefix string) []string {
	body, err := os.ReadFile(e.log)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, prefix) {
			out = append(out, line)
		}
	}
	return out
}

func (e *engine) configNames() []string {
	entries, err := os.ReadDir(filepath.Join(e.state, "configs"))
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

// config returns what a config holds.
func (e *engine) config(name string) (string, bool) {
	body, err := os.ReadFile(filepath.Join(e.state, "configs", name, "data"))
	if err != nil {
		return "", false
	}
	return string(body), true
}

func (e *engine) configID(name string) string {
	e.tb.Helper()
	body, err := os.ReadFile(filepath.Join(e.state, "configs", name, "id"))
	if err != nil {
		e.tb.Fatalf("config %s has no id: %v", name, err)
	}
	return strings.TrimSpace(string(body))
}

func (e *engine) addConfig(name, data string) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "configs", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	for file, body := range map[string]string{"data": data, "id": "added-" + name} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
			e.tb.Fatal(err)
		}
	}
}

func (e *engine) addService(name string) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "services")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
		e.tb.Fatal(err)
	}
}

// labels lists the labels added to a service, as K=V.
func (e *engine) labels(service string) []string {
	body, err := os.ReadFile(filepath.Join(e.state, "services", service+".labels"))
	if err != nil {
		return nil
	}
	return strings.Fields(string(body))
}

// configEnv reads the environment the last `docker stack config` was run in.
func (e *engine) configEnv() map[string]string {
	e.tb.Helper()
	body, err := os.ReadFile(filepath.Join(e.state, "config-env"))
	if err != nil {
		e.tb.Fatalf("the stack was never rendered: %v", err)
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			out[k] = v
		}
	}
	return out
}

func hash12(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])[:12]
}

// stage is a folder laid out as the deployer's image is: deploy/ holding the
// scripts a deploy runs, which are the real ones, and the files they read,
// which are stand-ins; and a scripts/ folder beside it.
type stage struct {
	tb     testing.TB
	root   string
	deploy string
	tmp    string
	home   string
	eng    *engine
}

// realScripts are the scripts a stage holds as they are in deploy/.
var realScripts = []string{
	"deploy", "deployer", "lock", "values", "resume", "order", "pull-images",
	"ask-registry", "ask-site", "public.env.example",
}

const stageRegistry = "registry.example.invalid/owner\n"

func newStage(tb testing.TB) *stage {
	tb.Helper()
	root := tb.TempDir()
	st := &stage{
		tb:     tb,
		root:   root,
		deploy: filepath.Join(root, "deploy"),
		tmp:    filepath.Join(root, "tmp"),
		home:   filepath.Join(root, "home"),
		eng:    newEngine(tb),
	}
	for _, d := range []string{st.deploy, st.tmp, st.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			tb.Fatal(err)
		}
	}
	for _, name := range realScripts {
		installScript(tb, root, name)
	}
	for name, body := range map[string]string{
		"registry":           stageRegistry,
		"Caddyfile":          "# a Caddyfile\n",
		"Dockerfile.caddy":   "FROM scratch\n# a caddy of this test\n",
		"dynamic-dns.local":  "# local\n",
		"dynamic-dns.public": "# public\n",
		"stack.yaml":         "",
		"stack.local.yaml":   "",
		"stack.public.yaml":  "",
		"migrate.yaml":       "",
		"publish.yaml":       "",
	} {
		st.write("deploy/"+name, body, 0o644)
	}
	return st
}

func (st *stage) write(rel, body string, mode os.FileMode) {
	st.tb.Helper()
	path := filepath.Join(st.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		st.tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		st.tb.Fatal(err)
	}
}

func (st *stage) env(extra ...string) []string {
	env := append([]string{"TMPDIR=" + st.tmp}, st.eng.env()...)
	return baseEnv(st.home, append(env, extra...)...)
}

// run runs a script of the stage's deploy/ folder from the stage's root.
func (st *stage) run(stdin, script string, args ...string) result {
	return st.runWith(nil, stdin, script, args...)
}

func (st *stage) runWith(extra []string, stdin, script string, args ...string) result {
	st.tb.Helper()
	return run(st.root, st.env(extra...), stdin, filepath.Join(st.deploy, script), args...)
}

// runScripts runs a script of the stage's scripts/ folder.
func (st *stage) runScripts(extra []string, script string, args ...string) result {
	st.tb.Helper()
	return run(st.root, st.env(extra...), "", filepath.Join(st.root, "scripts", script), args...)
}

func (st *stage) example() string {
	st.tb.Helper()
	return readExample(st.tb)
}

func (st *stage) caddyTag() string {
	body, err := os.ReadFile(filepath.Join(st.deploy, "Dockerfile.caddy"))
	if err != nil {
		st.tb.Fatal(err)
	}
	return hash12(string(body))
}

func readExample(tb testing.TB) string {
	tb.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "public.env.example"))
	if err != nil {
		tb.Fatal(err)
	}
	return string(body)
}

// exampleVariables are the NAME of every NAME=value line of the example.
func exampleVariables(tb testing.TB) []string {
	tb.Helper()
	var out []string
	for _, line := range strings.Split(readExample(tb), "\n") {
		if name, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") && name != "" {
			out = append(out, name)
		}
	}
	return out
}

const (
	lockOf   = "nommie-%s_deploy-lock"
	valuesOf = "nommie-%s_values"
)
