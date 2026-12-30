package deployscripts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// statefulDocker stands for the docker command. It records every call in
// DOCKER_LOG and keeps a swarm's configs and services as files under
// DOCKER_STATE, so that the scripts' use of configs (the lock and the values)
// can be run for real. It answers the questions deploy/scripts/deploy asks
// with fixed, healthy answers, and is set through the environment:
//
//	DOCKER_HAVE          images on the host, space separated; `image inspect`
//	                     succeeds for these alone
//	                     and for those pulled or run by a service. `image ls`
//	                     of a repository lists its own, in this order
//	DOCKER_TIMES         image=commit-time pairs, the label nommie.commit-time,
//	                     100 for an image not named; image= is one with none
//	DOCKER_SERVES        image=boundary-time,boundary-name,reason, separated by
//	                     spaces: the label nommie.serves-from, "0 all history"
//	                     for an image not named; image= is one with none
//	DOCKER_TAGS_AS_HELD  image=yes or image=no pairs, the label
//	                     nommie.tags-as-held, no for an image not named
//	DOCKER_SCHEMA_RECORD the row psql prints when asked for the schema record,
//	                     "<tag> <commit time> <boundary time> <boundary name>
//	                     <reason> <yes|no>"; nothing when unset, as for a
//	                     database that has none
//	DOCKER_SCHEMA_RECORD_FAIL set: psql, asked for it, prints this on standard
//	                     error and exits 2
//	DOCKER_SCHEMA_RECORD_BLOCK 1: psql, asked for it, sleeps 60 seconds
//	DOCKER_RUNNING_IMAGE the image the backend service runs now, if any
//	DOCKER_NETWORK_UP    1: every network exists, and none can be removed;
//	                     stack: the networks <stack>_default, _edge and
//	                     _poller exist while the stack <stack> is kept
//	                     (engine.addStack). Otherwise, and beside those of
//	                     stack, the networks kept exist (engine.addNetwork,
//	                     or `network create`)
//	DOCKER_NETWORK_RANGES the ranges `network inspect` prints for a network,
//	                     space separated, 10.0.5.0/24 when unset; none for a
//	                     network with no range
//	DOCKER_NETWORK_STUCK names of networks kept that neither `network rm`
//	                     nor the removal of their stack removes
//	DOCKER_PULL_FAIL     1 makes `pull` fail
//	DOCKER_FAIL          verb:noun pairs whose commands fail, such as stack:deploy
//	DOCKER_NO_SWARM      set: every config command answers as with no swarm
//	DOCKER_ASK_SITE_BLOCK 1: the last check's container runs until removed
//	DOCKER_ASK_SITE_EXIT the exit code of the last check's container
//	DOCKER_TAGGED        a file that records each `buildx imagetools create`
//	DOCKER_SERVICES      kept: only the services kept under DOCKER_STATE
//	                     exist; otherwise every service asked about exists,
//	                     healthy, unless kept with other answers
//	DOCKER_PULL_FAIL_FOR images whose `pull` fails, space separated
//	DOCKER_BUILT_FROM    image=commit pairs: the /deploy/built-from that
//	                     `run --entrypoint cat` reads from a deployer image
//	DOCKER_JOB_STATE     the state of a job's task, complete when unset; its
//	                     error is "the fake's task error"
//	DOCKER_TASK_LOG      set: a task has a container, task-container, whose
//	                     log, printed on standard error, is this; unset, a
//	                     task has no container. The container is found by the
//	                     whole id of the first task `service ps` lists, task1
//	DOCKER_LOGS_FAIL     1: `logs` exits 1 after printing the log
//	DOCKER_CREATE_FAIL   1 makes `create` fail
//	DOCKER_START_FAIL    1 makes `start` fail, leaving the container created;
//	                     running makes it fail with the container running
//	DOCKER_START_WAIT    a file: `start` waits until it exists, up to 30s,
//	                     and records in DOCKER_STATE/start-waiting that it is
//	                     waiting
//	DOCKER_CONFIG_CREATE_WAIT the same for `config create`, recorded in
//	                     DOCKER_STATE/config-create-waiting
//	DOCKER_CONFIG_CREATE_WAIT_FOR the name of a config: only its creation
//	                     waits
//	DOCKER_CONFIG_RM_WAIT the same for `config rm`, recorded in
//	                     DOCKER_STATE/config-rm-waiting
//	DOCKER_CADDY_CONTAINERS how many running containers `ps -q` finds for a
//	                     Caddy service, 1 when unset
//	DOCKER_CADDY_REFUSE  set: `caddy reload` in Caddy's container fails,
//	                     printing this
//	DOCKER_POSTGRES_CONTAINERS how many running containers `ps -q` finds
//	                     for a Postgres service, 1 when unset, with ids
//	                     postgres-container1, postgres-container2, …
//	DOCKER_POSTGRES_PS_FAIL set: `ps -q` for a Postgres service prints this
//	                     on standard error and exits 1
//	DOCKER_POSTGRES_PS_BLOCK 1: `ps -q` for a Postgres service sleeps 60
//	                     seconds
//	DOCKER_POSTGRES_PS_LATE 1: the three settings above count only once the
//	                     schema record has been read, as for a fault that
//	                     begins after a deploy's check
//	DOCKER_PSQL_FAIL     set: `exec` into Postgres's container prints this on
//	                     standard error and exits 1, after recording the call
//	DOCKER_PSQL_BLOCK    1: `exec` into Postgres's container records the call
//	                     and then sleeps 60 seconds
//	DOCKER_SECRET_LS_BLOCK 1: `secret ls` sleeps 60 seconds. Of what a deploy
//	                     runs, status alone asks it
//	DOCKER_SELF_IMAGE    the image the deployer's own container was started
//	                     under, which `container inspect` of .Config.Image
//	                     prints for any container; unset, it fails as for a
//	                     container that does not exist
//	DOCKER_CONFIG_CREATE_FAIL_FOR names of configs whose `config create`
//	                     fails, space separated
//	DOCKER_CONFIG_CREATE_FAIL_ONCE the name of a config whose next
//	                     `config create` fails, and none after it
//	DOCKER_CHECK_EXITS   the exit codes of the containers that `run` a
//	                     deployer's check, one for each call and the last for
//	                     ever after, 0 when unset
//	DOCKER_CHECK_OUT     what such a container prints on standard output when
//	                     it exits 3
//	DOCKER_CHECK_ERR     what it prints on standard error when it exits other
//	                     than 0
//	DOCKER_CHECK_BLOCK   the number of the call, from 1, that sleeps 60 seconds
//	                     instead, once DOCKER_STATE/check-blocked exists
//	DOCKER_CHECK_PRUNED  1: the first such container finds its image gone from
//	                     the host, as after a prune, and exits 125
//	DOCKER_NO_REPORT     1: deploy_report holds no row, so an update of it
//	                     that returns its rows prints none, instead of 1
//	DOCKER_RUN_EXIT      the exit code of a container `run` with a --name,
//	                     other than the last check's and a deployer's check, 0
//	                     when unset
//	DOCKER_RUN_BLOCK     1: such a container runs until `kill` sends it a
//	                     signal, then ends as a process ended by it does
//	                     (130 for INT, 143 for TERM); while it runs,
//	                     DOCKER_STATE/run.<name>.running exists. Unblocked
//	                     after 30s, it exits 124
//	DOCKER_RUN_START_WAIT a file: such a container is still being made, and
//	                     `kill` fails as for no container, until the file
//	                     exists, up to 30s; meanwhile
//	                     DOCKER_STATE/run.<name>.starting exists
//
// DOCKER_STATE/config-changes holds a line, "created <name>" or "removed
// <name>", for each `config create` and `config rm` that ran to its end.
//
// `run` of nommie-deployer with `down local` runs the stage's own deployer.
// `image tag SOURCE TARGET` names an image (engine.imageName), and `image rm`
// of a name removes it. `stack ls` lists the stacks kept (engine.addStack),
// and `stack rm` removes one, with the networks kept that were created with its
// label.
// Caddy's volume, /etc/caddy, is the folder DOCKER_STATE/caddy
// (engine.caddyVolume). `exec` in one of Caddy's containers runs the command
// itself with that path put for /etc/caddy, chown doing nothing, so that a
// test reads what the volume holds; `caddy reload` succeeds when the file it
// names is there.
//
// `exec` into one of Postgres's containers runs nothing: each call is
// recorded under DOCKER_STATE/psql/<n>/, n counting from 1, as args, the
// arguments after the container's id one to a line, and stdin, what it read
// on standard input. A call that asks for the schema record, and writes
// nothing, is recorded the same way under DOCKER_STATE/schema-record/<n>/
// instead, and answers by the settings above alone.
//
// A service kept under DOCKER_STATE (engine.setService) answers with its
// image, its labels, its replicas, its running tasks and, when kept with one,
// its environment; otherwise the environment is a fixed one of Caddy's.
// `secret ls` lists the secrets kept under DOCKER_STATE (engine.addSecret). Any service answers
// with the update states engine.setUpdates gives it, and with none otherwise. A container
// (engine.addContainer, or `create`) has a state, an exit code, labels and
// the arguments it was created with.
//
// A deploy calls it some sixty times, so it names bash by its path: finding
// bash through env adds about a third to the cost of a short call.
const statefulDocker = `#!/bin/bash
echo "$*" >> "$DOCKER_LOG"
state=$DOCKER_STATE
shopt -s extglob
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

# json TEXT prints a JSON string, and json_object an object from the
# NAME=value lines on standard input.
json() {
  local s=$1
  s=${s//\\/\\\\} s=${s//\"/\\\"} s=${s//$'\t'/\\t} s=${s//$'\r'/\\r}
  printf '"%s"' "$s"
}
json_object() {
  local line sep=
  printf '{'
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    printf '%s%s:%s' "$sep" "$(json "${line%%=*}")" "$(json "${line#*=}")"
    sep=,
  done
  printf '}'
}

# service_kept NAME succeeds when a test kept the service under the state.
service_kept() { [ -e "$state/services/$1" ]; }

# service_known NAME succeeds when the service exists: kept, or any service
# unless only kept ones exist.
service_known() { service_kept "$1" || [ "${DOCKER_SERVICES:-}" != kept ]; }

# service_value NAME FILE DEFAULT prints a kept service's value.
service_value() {
  if [ -f "$state/services/$1.$2" ]; then cat "$state/services/$1.$2"; else echo "$3"; fi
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
    if [ -n "${DOCKER_CONFIG_CREATE_WAIT:-}" ] && [ "${DOCKER_CONFIG_CREATE_WAIT_FOR:-$3}" = "$3" ]; then
      touch "$state/config-create-waiting"
      for ((i = 0; i < 300; i++)); do [ -e "$DOCKER_CONFIG_CREATE_WAIT" ] && break; sleep 0.1; done
    fi
    name=$3
    for failing in ${DOCKER_CONFIG_CREATE_FAIL_FOR:-}; do
      if [ "$failing" = "$name" ]; then echo "fake docker: creating the config $name fails" >&2; exit 1; fi
    done
    if [ "${DOCKER_CONFIG_CREATE_FAIL_ONCE:-}" = "$name" ] && [ ! -e "$state/config-create-failed" ]; then
      touch "$state/config-create-failed"
      echo "fake docker: creating the config $name fails once" >&2
      exit 1
    fi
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
    echo "created $name" >> "$state/config-changes"
    ;;
  "config inspect")
    no_swarm
    name=$(config_find "$3") || { echo "Status: Error: no such config: $3, Code: 1" >&2; exit 1; }
    case $(format_arg "$@") in
      '{{json .}}')
        printf '{"ID":"%s","Spec":{"Name":"%s","Data":"%s"}}\n' \
          "$(cat "$state/configs/$name/id")" "$name" "$(base64 -w0 < "$state/configs/$name/data")"
        ;;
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
      case $n in "$filter"*)
        case $(format_arg "$@") in *.ID*) echo "$(cat "$d/id") $n" ;; *) echo "$n" ;; esac
        ;;
      esac
    done
    ;;
  "config rm")
    no_swarm
    if [ -n "${DOCKER_CONFIG_RM_WAIT:-}" ]; then
      touch "$state/config-rm-waiting"
      for ((i = 0; i < 300; i++)); do [ -e "$DOCKER_CONFIG_RM_WAIT" ] && break; sleep 0.1; done
    fi
    name=$(config_find "$3") || { echo "Error response from daemon: config $3 not found" >&2; exit 1; }
    rm -rf "$state/configs/$name"
    echo "$3"
    echo "removed $name" >> "$state/config-changes"
    ;;
  "service inspect")
    name=$3
    format=$(format_arg "$@")
    if [ -n "$format" ] && ! service_known "$name"; then
      echo "Status: Error: no such service: $name, Code: 1" >&2
      exit 1
    fi
    case $format in
      '{{json .}}')
        image=
        if [ -f "$state/services/$name.image" ]; then
          image=$(cat "$state/services/$name.image")
        elif [[ $name == *_backend ]]; then
          if [ -z "${DOCKER_RUNNING_IMAGE:-}" ] && ! service_kept "$name"; then exit 1; fi
          image=${DOCKER_RUNNING_IMAGE:-nommie-backend:kept}
        fi
        labels={}
        if [ -f "$state/services/$name.labels" ]; then labels=$(json_object < "$state/services/$name.labels"); fi
        env= sep=
        while IFS= read -r line; do
          [ -n "$line" ] || continue
          env+=$sep$(json "$line") sep=,
        done < <(if [ -f "$state/services/$name.env" ]; then cat "$state/services/$name.env"; else echo "SITE_ADDRESS=https://localhost:8443"; fi)
        printf '{"Spec":{"Labels":%s,"TaskTemplate":{"ContainerSpec":{"Image":%s,"Env":[%s]}},"Mode":{"Replicated":{"Replicas":%s}}}}\n' \
          "$labels" "$(json "$image")" "$env" "$(service_value "$name" replicas 1)"
        ;;
      *ContainerSpec.Image*)
        if [ -f "$state/services/$name.image" ]; then
          cat "$state/services/$name.image"
          exit 0
        fi
        case $name in
          *_backend) 
            if [ -z "${DOCKER_RUNNING_IMAGE:-}" ] && ! service_kept "$name"; then exit 1; fi
            echo "${DOCKER_RUNNING_IMAGE:-nommie-backend:kept}"
            ;;
          *) exit 1 ;;
        esac
        ;;
      *Spec.Labels*nommie.started-by*)
        value=
        if [ -f "$state/services/$name.labels" ]; then
          value=$(sed -n 's/^nommie.started-by=//p' "$state/services/$name.labels" | tail -n 1)
        fi
        echo "$value"
        ;;
      *'Spec.Labels "nommie.held-for"'*)
        value=
        if [ -f "$state/services/$name.labels" ]; then
          value=$(sed -n 's/^nommie.held-for=//p' "$state/services/$name.labels" | tail -n 1)
        fi
        echo "$value"
        ;;
      *'Spec.Labels "nommie.version"'*)
        value=
        if [ -f "$state/services/$name.labels" ]; then
          value=$(sed -n 's/^nommie.version=//p' "$state/services/$name.labels" | tail -n 1)
        fi
        echo "$value"
        ;;
      *ContainerSpec.Env*)
        if [ -f "$state/services/$name.env" ]; then cat "$state/services/$name.env"; else echo "SITE_ADDRESS=https://localhost:8443"; fi
        echo
        ;;
      *JobStatus*) echo 1 ;;
      *Replicated.Replicas*) service_value "$name" replicas 1 ;;
      *UpdateStatus*)
        # One state for each question, the last for ever after.
        updates=$state/services/$name.updates
        if [ -s "$updates" ]; then
          echo "$(head -n 1 "$updates") the fake's message"
          if [ "$(wc -l < "$updates")" -gt 1 ]; then sed -i 1d "$updates"; fi
        else
          echo
        fi
        ;;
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
      if [ "$prev" = --label-rm ] && [ -f "$state/services/$name.labels" ]; then
        sed -i "/^$a=/d" "$state/services/$name.labels"
      fi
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
    # service_line NAME prints a service as the format asks.
    service_line() {
      case $(format_arg "$@") in
        *Replicas*) echo "$1 $(service_value "$1" running "$(service_value "$1" replicas 1)")/$(service_value "$1" replicas 1)" ;;
        *) echo "$1" ;;
      esac
    }
    listed=0
    for f in "$state"/services/*; do
      [ -f "$f" ] || continue
      n=$(basename "$f")
      [[ $n != *.* ]] || continue
      case $n in "$filter"*) service_line "$n" "$@"; listed=1 ;; esac
    done
    # A filter that ends in _ asks for every service of a stack.
    if [[ $filter == *_ ]]; then
      if [ "${DOCKER_SERVICES:-}" != kept ]; then
        for short in backend caddy poller postgres; do
          if service_kept "$filter$short"; then continue; fi
          if [ $short = backend ] && [ -z "${DOCKER_RUNNING_IMAGE:-}" ]; then continue; fi
          service_line "$filter$short" "$@"
        done
      fi
      exit 0
    fi
    # A backend that runs no image is not deployed.
    if [ $listed -eq 0 ] && [ "${DOCKER_SERVICES:-}" != kept ] &&
      [[ $filter != *_backend || -n "${DOCKER_RUNNING_IMAGE:-}" ]]; then service_line "$filter" "$@"; fi
    ;;
  "service ps")
    count=$(service_value "${!#}" running 1)
    for ((i = 1; i <= count; i++)); do echo "task$i"; done
    ;;
  "stack services")
    echo "${3}_backend"
    for f in "$state/services/${3}"_*; do
      [ -f "$f" ] || continue
      n=$(basename "$f")
      [[ $n != *.* && $n != "${3}_backend" ]] || continue
      echo "$n"
    done
    ;;
  "stack ls")
    for f in "$state"/stacks/*; do
      [ -f "$f" ] && basename "$f"
    done
    ;;
  "stack rm")
    shift 2
    for name in "$@"; do
      rm -f "$state/stacks/$name"
      for f in "$state"/networks/*; do
        [ -f "$f" ] && [ "$(cat "$f")" = "com.docker.stack.namespace=$name" ] || continue
        [[ " ${DOCKER_NETWORK_STUCK:-} " == *" $(basename "$f") "* ]] || rm "$f"
      done
    done
    ;;
  "stack deploy")
    # Postgres's file alone holds no backend.
    if [[ " $* " != *" postgres.yaml "* || " $* " == *" stack.yaml "* ]]; then
      echo "${!#} ${BACKEND_REPLICAS:-}" >> "$state/stack-replicas"
    fi
    ;;
  "stack config" | "volume ls") ;;
  "secret inspect") exit 1 ;;
  "secret ls")
    no_swarm
    if [ "${DOCKER_SECRET_LS_BLOCK:-}" = 1 ]; then exec sleep 60; fi
    for f in "$state"/secrets/*; do
      [ -f "$f" ] && basename "$f"
    done
    ;;
  "network inspect")
    found=0
    [ ! -f "$state/networks/$3" ] || found=1
    case ${DOCKER_NETWORK_UP:-} in
      1) found=1 ;;
      stack)
        case $3 in
          *_default | *_edge | *_poller) [ ! -f "$state/stacks/${3%_*}" ] || found=1 ;;
        esac
        ;;
    esac
    [ $found -eq 1 ] || { echo "Error response from daemon: network $3 not found" >&2; exit 1; }
    case $(format_arg "$@") in
      '') ;;
      *IPAM*Subnet*)
        ranges=${DOCKER_NETWORK_RANGES:-10.0.5.0/24}
        [ "$ranges" = none ] || printf '%s\n' $ranges
        echo
        ;;
      *) echo "fake docker: format not supported" >&2; exit 1 ;;
    esac
    ;;
  "network create")
    mkdir -p "$state/networks"
    [ ! -f "$state/networks/${!#}" ] ||
      { echo "Error response from daemon: network with name ${!#} already exists" >&2; exit 1; }
    label=
    prev=
    for a in "$@"; do
      if [ "$prev" = --label ]; then label=$a; fi
      prev=$a
    done
    echo "$label" > "$state/networks/${!#}"
    ;;
  "network rm")
    if [ ! -f "$state/networks/$3" ] || [[ " ${DOCKER_NETWORK_STUCK:-} " == *" $3 "* ]]; then
      echo "Error response from daemon: network $3 cannot be removed" >&2
      exit 1
    fi
    rm "$state/networks/$3"
    ;;
  "image tag")
    mkdir -p "$state/image-names"
    echo "$3" > "$state/image-names/$4"
    ;;
  "image rm")
    shift 2
    for name in "$@"; do
      [ -f "$state/image-names/$name" ] || { echo "Error response from daemon: No such image: $name" >&2; exit 1; }
      rm -f "$state/image-names/$name"
    done
    ;;
  kill\ *)
    signal= prev=
    for a in "$@"; do
      if [ "$prev" = --signal ]; then signal=$a; fi
      prev=$a
    done
    [ -e "$state/run.${!#}.running" ] || { echo "Error response from daemon: No such container: ${!#}" >&2; exit 1; }
    echo "${signal:-KILL}" > "$state/run.${!#}.signal"
    ;;
  "info --format") echo "2026-01-01T00:01:00Z" ;;
  "inspect --type") echo 'running "2026-01-01T00:00:00Z"' ;;
  inspect\ *)
    case $(format_arg "$@") in
      *Status.Err*) echo "the fake's task error" ;;
      *) echo "1 ${DOCKER_JOB_STATE:-complete}" ;;
    esac
    ;;
  logs\ *)
    [ "${!#}" = task-container ] && [ -n "${DOCKER_TASK_LOG:-}" ] ||
      { echo "Error response from daemon: No such container: ${!#}" >&2; exit 1; }
    printf '%s\n' "$DOCKER_TASK_LOG" >&2
    [ "${DOCKER_LOGS_FAIL:-}" != 1 ] || exit 1
    ;;
  "image ls")
    # Of one repository, in the order DOCKER_HAVE names them.
    for have in ${DOCKER_HAVE:-}; do
      if [ "${have%%:*}" = "$3" ]; then echo "$have"; fi
    done
    ;;
  "image inspect")
    # label_of PAIRS DEFAULT prints the value PAIRS gives the image.
    label_of() {
      local entry value=$2
      for entry in $1; do
        if [ "${entry%%=*}" = "$image" ]; then value=${entry#*=}; fi
      done
      echo "$value"
    }
    image=$3
    known=0
    for have in ${DOCKER_HAVE:-} ${DOCKER_RUNNING_IMAGE:-} nommie-backend:kept; do
      if [ "${have%%@*}" = "$image" ]; then known=1; fi
    done
    if grep -qxF -- "$image" "$state/pulled" 2>/dev/null; then known=1; fi
    for f in "$state"/services/*.image; do
      if [ -f "$f" ] && [ "$(sed 's/@.*//' "$f")" = "$image" ]; then known=1; fi
    done
    [ $known -eq 1 ] || exit 1
    case $(format_arg "$@") in
      '{{json .Config.Labels}}')
        printf 'nommie.commit-time=%s\nnommie.serves-from=%s\nnommie.tags-as-held=%s\n' \
          "$(label_of "${DOCKER_TIMES:-}" 100)" "$(label_of "${DOCKER_SERVES:-}" 0,all,history | tr , ' ')" \
          "$(label_of "${DOCKER_TAGS_AS_HELD:-}" no)" | json_object
        echo
        ;;
      *nommie.commit-time*) label_of "${DOCKER_TIMES:-}" 100 ;;
      *nommie.serves-from*) label_of "${DOCKER_SERVES:-}" 0,all,history | tr , ' ' ;;
      *nommie.tags-as-held*) label_of "${DOCKER_TAGS_AS_HELD:-}" no ;;
    esac
    ;;
  pull\ *)
    [ "${DOCKER_PULL_FAIL:-}" != 1 ] || exit 1
    for failing in ${DOCKER_PULL_FAIL_FOR:-}; do
      if [ "$failing" = "${!#}" ]; then echo "fake docker: pulling ${!#} fails" >&2; exit 1; fi
    done
    echo "${!#}" >> "$state/pulled"
    ;;
  "ps -q")
    case " $* " in
      *" label=com.docker.swarm.service.name="*"_caddy "*)
        for ((i = 1; i <= ${DOCKER_CADDY_CONTAINERS:-1}; i++)); do echo "caddy-container$i"; done
        ;;
      *" label=com.docker.swarm.service.name="*"_postgres "*)
        if [ "${DOCKER_POSTGRES_PS_LATE:-}" = 1 ] && [ ! -d "$state/schema-record" ]; then echo postgres-container1; exit 0; fi
        if [ -n "${DOCKER_POSTGRES_PS_FAIL:-}" ]; then echo "$DOCKER_POSTGRES_PS_FAIL" >&2; exit 1; fi
        if [ "${DOCKER_POSTGRES_PS_BLOCK:-}" = 1 ]; then exec sleep 60; fi
        for ((i = 1; i <= ${DOCKER_POSTGRES_CONTAINERS:-1}; i++)); do echo "postgres-container$i"; done
        ;;
    esac
    ;;
  exec\ *)
    shift
    while [ $# -gt 0 ]; do
      case $1 in
        -i) shift ;;
        -u) shift 2 ;;
        *) break ;;
      esac
    done
    id=$1
    shift
    if [[ $id == postgres-container* ]]; then
      sql=$(cat; echo .)
      kind=psql
      if [[ $sql == *schema_record* && $sql != *INSERT* ]]; then kind=schema-record; fi
      mkdir -p "$state/$kind"
      n=1
      while ! mkdir "$state/$kind/$n" 2>/dev/null; do n=$((n + 1)); done
      printf '%s\n' "$@" > "$state/$kind/$n/args"
      printf '%s' "${sql%.}" > "$state/$kind/$n/stdin"
      if [ $kind = schema-record ]; then
        if [ -n "${DOCKER_SCHEMA_RECORD_FAIL:-}" ]; then echo "$DOCKER_SCHEMA_RECORD_FAIL" >&2; exit 2; fi
        if [ "${DOCKER_SCHEMA_RECORD_BLOCK:-}" = 1 ]; then exec sleep 60; fi
        [ -z "${DOCKER_SCHEMA_RECORD:-}" ] || echo "$DOCKER_SCHEMA_RECORD"
        exit 0
      fi
      if [ -n "${DOCKER_PSQL_FAIL:-}" ]; then echo "$DOCKER_PSQL_FAIL" >&2; exit 1; fi
      if [ "${DOCKER_PSQL_BLOCK:-}" = 1 ]; then exec sleep 60; fi
      if [[ $sql == *RETURNING* ]] && [ "${DOCKER_NO_REPORT:-}" != 1 ]; then echo 1; fi
      exit 0
    fi
    [[ $id == caddy-container* ]] || { echo "Error response from daemon: No such container: $id" >&2; exit 1; }
    args=("${@//\/etc\/caddy/$state/caddy}")
    if [ "${args[0]}" = caddy ]; then
      if [ -n "${DOCKER_CADDY_REFUSE:-}" ]; then echo "$DOCKER_CADDY_REFUSE" >&2; exit 1; fi
      config= prev=
      for a in "${args[@]}"; do
        if [ "$prev" = --config ]; then config=$a; fi
        prev=$a
      done
      [ -f "$config" ] || { echo "reading config from file: open $config: no such file or directory" >&2; exit 1; }
      exit 0
    fi
    # The files are root's in the real volume; here they stay the test's.
    chown() { :; }
    export -f chown
    if [ "${args[0]}" = sh ]; then args[0]=bash; fi
    exec "${args[@]}"
    ;;
  "ps --all" | "ps -a")
    if [[ " $* " == *" label=com.docker.swarm.task.id="* ]]; then
      if [ -n "${DOCKER_TASK_LOG:-}" ] && [[ " $* " == *" label=com.docker.swarm.task.id=task1 "* ]]; then echo task-container; fi
      exit 0
    fi
    filter= prev=
    for a in "$@"; do
      if [ "$prev" = --filter ]; then filter=${a#name=}; fi
      prev=$a
    done
    for d in "$state"/containers/*/; do
      [ -d "$d" ] || continue
      n=$(basename "$d")
      case $n in *"$filter"*) echo "$n" ;; esac
    done
    ;;
  "container inspect")
    case $(format_arg "$@") in
      *Config.Image*)
        [ -n "${DOCKER_SELF_IMAGE:-}" ] || { echo "Error: No such container: ${!#}" >&2; exit 1; }
        echo "$DOCKER_SELF_IMAGE"
        exit 0
        ;;
    esac
    d=$state/containers/$3
    [ -d "$d" ] || { echo "Error: No such container: $3" >&2; exit 1; }
    if [ "$(format_arg "$@")" = '{{json .}}' ]; then
      printf '{"State":{"Status":"%s","ExitCode":%s},"Config":{"Labels":%s}}\n' \
        "$(cat "$d/status")" "$(cat "$d/exit")" "$(json_object < "$d/labels")"
      exit 0
    fi
    version=$(sed -n 's/^nommie.automatic-deploy=//p' "$d/labels")
    echo "$(cat "$d/status") $(cat "$d/exit") $version"
    ;;
  create\ *)
    [ "${DOCKER_CREATE_FAIL:-}" != 1 ] || { echo "fake docker: create fails" >&2; exit 1; }
    name= prev=
    labels=()
    for a in "$@"; do
      if [ "$prev" = --name ]; then name=$a; fi
      if [ "$prev" = --label ]; then labels+=("$a"); fi
      prev=$a
    done
    mkdir -p "$state/containers"
    if ! mkdir "$state/containers/$name" 2>/dev/null; then
      echo "Error response from daemon: Conflict. The container name \"/$name\" is already in use" >&2
      exit 1
    fi
    printf '%s\n' "${labels[@]}" > "$state/containers/$name/labels"
    echo created > "$state/containers/$name/status"
    echo 0 > "$state/containers/$name/exit"
    echo "$*" > "$state/containers/$name/args"
    echo "c$RANDOM"
    ;;
  start\ *)
    if [ -n "${DOCKER_START_WAIT:-}" ]; then
      touch "$state/start-waiting"
      for ((i = 0; i < 300; i++)); do [ -e "$DOCKER_START_WAIT" ] && break; sleep 0.1; done
    fi
    [ "${DOCKER_START_FAIL:-}" != 1 ] || { echo "fake docker: start fails" >&2; exit 1; }
    d=$state/containers/${!#}
    if [ "${DOCKER_START_FAIL:-}" = running ]; then
      [ ! -d "$d" ] || echo running > "$d/status"
      echo "fake docker: start fails" >&2
      exit 1
    fi
    [ -d "$d" ] || { echo "Error: No such container: ${!#}" >&2; exit 1; }
    echo running > "$d/status"
    ;;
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
      *" --entrypoint cat "*" /deploy/built-from ")
        args=("$@")
        image=${args[$((${#args[@]} - 2))]}
        for entry in ${DOCKER_BUILT_FROM:-}; do
          if [ "${entry%%=*}" = "$image" ]; then echo "${entry#*=}"; exit 0; fi
        done
        echo "fake docker: no built-from for $image" >&2
        exit 1
        ;;
      # The command follows the image; an environment may be named check.
      *"/nommie-deployer:"+([^ ])" check "*)
        echo >> "$state/checks"
        n=$(wc -l < "$state/checks")
        if [ "${DOCKER_CHECK_BLOCK:-}" = "$n" ]; then
          touch "$state/check-blocked"
          exec sleep 60
        fi
        if [ "${DOCKER_CHECK_PRUNED:-}" = 1 ] && [ "$n" -eq 1 ]; then
          rm -f "$state/pulled"
          echo "docker: Error response from daemon: No such image" >&2
          exit 125
        fi
        exits=(${DOCKER_CHECK_EXITS:-0})
        if [ "$n" -gt ${#exits[@]} ]; then n=${#exits[@]}; fi
        code=${exits[$((n - 1))]}
        if [ "$code" = 3 ]; then printf '%s\n' "${DOCKER_CHECK_OUT:-}"; fi
        if [ "$code" != 0 ]; then printf '%s\n' "${DOCKER_CHECK_ERR:-}" >&2; fi
        exit "$code"
        ;;
      # A take-down of local staging runs the stage's own deployer, with only
      # the variables that -e names. LOCK_ID is the one it reads.
      *" nommie-deployer:"+([^ ])" down local ")
        [[ " $* " == *" -e LOCK_ID "* ]] || unset LOCK_ID
        exec "$PWD/deploy/scripts/deployer" down local
        ;;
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
    name= prev=
    for a in "$@"; do
      if [ "$prev" = --name ]; then name=$a; fi
      prev=$a
    done
    [ -n "$name" ] || exit 0
    if [ -n "${DOCKER_RUN_START_WAIT:-}" ]; then
      touch "$state/run.$name.starting"
      for ((i = 0; i < 300; i++)); do [ -e "$DOCKER_RUN_START_WAIT" ] && break; sleep 0.1; done
      rm -f "$state/run.$name.starting"
    fi
    if [ "${DOCKER_RUN_BLOCK:-}" = 1 ]; then
      touch "$state/run.$name.running"
      for ((i = 0; i < 300; i++)); do
        if [ -f "$state/run.$name.signal" ]; then
          signal=$(cat "$state/run.$name.signal")
          rm -f "$state/run.$name.running" "$state/run.$name.signal"
          case $signal in INT) exit 130 ;; TERM) exit 143 ;; *) exit 137 ;; esac
        fi
        sleep 0.1
      done
      rm -f "$state/run.$name.running"
      exit 124
    fi
    exit "${DOCKER_RUN_EXIT:-0}"
    ;;
  rm\ *)
    pidfile=$state/ask.${!#}.pid
    if [ -f "$pidfile" ]; then
      kill "$(cat "$pidfile")" 2>/dev/null || true
      rm -f "$pidfile"
    fi
    d=$state/containers/${!#}
    if [ -d "$d" ]; then
      if [ "$(cat "$d/status")" = running ] && [ "$2" != --force ]; then
        echo "Error response from daemon: cannot remove container ${!#}: container is running" >&2
        exit 1
      fi
      rm -rf "$d"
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
	installGo(tb, e.bin)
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
	if err := os.MkdirAll(e.caddyVolume(), 0o755); err != nil {
		e.tb.Fatal(err)
	}
	e.vars = map[string]string{"DOCKER_NETWORK_UP": "1"}
}

// caddyVolume is the folder that stands for Caddy's volume, /etc/caddy. It
// starts empty, as a new volume does.
func (e *engine) caddyVolume() string { return filepath.Join(e.state, "caddy") }

// addCaddySet puts a set of Caddy's files in its volume, as an earlier
// deploy left it, and when current is true names it in current.
func (e *engine) addCaddySet(name string, current bool) {
	e.tb.Helper()
	dir := filepath.Join(e.caddyVolume(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	for _, file := range caddyFiles {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("# earlier\n"), 0o644); err != nil {
			e.tb.Fatal(err)
		}
	}
	if current {
		if err := os.WriteFile(filepath.Join(e.caddyVolume(), "current"), []byte(name+"\n"), 0o644); err != nil {
			e.tb.Fatal(err)
		}
	}
}

// caddyEntries lists what the volume holds at its top, hidden entries
// included.
func (e *engine) caddyEntries() []string {
	e.tb.Helper()
	entries, err := os.ReadDir(e.caddyVolume())
	if err != nil {
		e.tb.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

// caddyCurrent reads current from the volume, and whether there is one.
func (e *engine) caddyCurrent() (string, bool) {
	body, err := os.ReadFile(filepath.Join(e.caddyVolume(), "current"))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(body)), true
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

// service is what a kept service answers. An empty Image leaves the answer
// to DOCKER_RUNNING_IMAGE, or for a backend to nommie-backend:kept, which is on
// the host; Labels are K=V; Env, NAME=value, answers the
// question of its environment when not nil.
type service struct {
	Image    string
	Labels   []string
	Replicas int
	Running  int
	Env      []string
}

// setService keeps a service under the state, replacing any kept before.
func (e *engine) setService(name string, s service) {
	e.tb.Helper()
	e.addService(name)
	dir := filepath.Join(e.state, "services")
	files := map[string]string{
		name + ".labels":   strings.Join(s.Labels, "\n") + "\n",
		name + ".replicas": strconv.Itoa(s.Replicas),
		name + ".running":  strconv.Itoa(s.Running),
	}
	if s.Image != "" {
		files[name+".image"] = s.Image
	}
	if s.Env != nil {
		files[name+".env"] = ""
		for _, line := range s.Env {
			files[name+".env"] += line + "\n"
		}
	} else if err := os.Remove(filepath.Join(dir, name+".env")); err != nil && !os.IsNotExist(err) {
		e.tb.Fatal(err)
	}
	for file, body := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
			e.tb.Fatal(err)
		}
	}
}

// stackReplicas lists the BACKEND_REPLICAS each `stack deploy` of a stack was
// run with, in order.
func (e *engine) stackReplicas(stack string) []string {
	body, err := os.ReadFile(filepath.Join(e.state, "stack-replicas"))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		if name, replicas, ok := strings.Cut(line, " "); ok && name == stack {
			out = append(out, replicas)
		}
	}
	return out
}

// addStack keeps a stack of that name in the swarm, which `stack ls` lists.
func (e *engine) addStack(name string) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "stacks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
		e.tb.Fatal(err)
	}
}

// addNetwork keeps a network, as one a deploy made and labelled as the
// stack's, or as one of no stack when stack is empty.
func (e *engine) addNetwork(name, stack string) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "networks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	label := ""
	if stack != "" {
		label = "com.docker.stack.namespace=" + stack
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(label+"\n"), 0o644); err != nil {
		e.tb.Fatal(err)
	}
}

// networkKept reports whether a network is kept in the swarm.
func (e *engine) networkKept(name string) bool {
	_, err := os.Stat(filepath.Join(e.state, "networks", name))
	return err == nil
}

// stacks lists the stacks kept in the swarm.
func (e *engine) stacks() []string {
	entries, err := os.ReadDir(filepath.Join(e.state, "stacks"))
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

// imageName says which image a name given by `image tag` stands for, and
// whether there is such a name.
func (e *engine) imageName(name string) (string, bool) {
	body, err := os.ReadFile(filepath.Join(e.state, "image-names", name))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(body)), true
}

// setImageName gives an image a name, as `image tag` does.
func (e *engine) setImageName(name, image string) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "image-names")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(image+"\n"), 0o644); err != nil {
		e.tb.Fatal(err)
	}
}

// addSecret keeps a secret of that name in the swarm.
func (e *engine) addSecret(name string) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "secrets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
		e.tb.Fatal(err)
	}
}

// setUpdates makes a service answer the question of its update's state with
// each of states in turn, the last one for every question after.
func (e *engine) setUpdates(name string, states ...string) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "services")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".updates"), []byte(strings.Join(states, "\n")+"\n"), 0o644); err != nil {
		e.tb.Fatal(err)
	}
}

// removeService forgets a kept service.
func (e *engine) removeService(name string) {
	e.tb.Helper()
	matches, err := filepath.Glob(filepath.Join(e.state, "services", name+"*"))
	if err != nil {
		e.tb.Fatal(err)
	}
	for _, m := range matches {
		if base := filepath.Base(m); base == name || strings.HasPrefix(base, name+".") {
			if err := os.Remove(m); err != nil {
				e.tb.Fatal(err)
			}
		}
	}
}

// container is a container as the stand-in keeps it.
type container struct {
	Status string // created, running or exited
	Exit   int
	Labels []string // K=V
	Args   string   // the create command, for a container made by `create`
}

// addContainer keeps a container under the state, replacing any before.
func (e *engine) addContainer(name string, c container) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "containers", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.tb.Fatal(err)
	}
	for file, body := range map[string]string{
		"status": c.Status + "\n",
		"exit":   strconv.Itoa(c.Exit) + "\n",
		"labels": strings.Join(c.Labels, "\n") + "\n",
		"args":   c.Args + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
			e.tb.Fatal(err)
		}
	}
}

// containerOf reads a container the stand-in keeps.
func (e *engine) containerOf(name string) (container, bool) {
	e.tb.Helper()
	dir := filepath.Join(e.state, "containers", name)
	if _, err := os.Stat(dir); err != nil {
		return container{}, false
	}
	read := func(file string) string {
		body, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			e.tb.Fatal(err)
		}
		return strings.TrimSpace(string(body))
	}
	exit, err := strconv.Atoi(read("exit"))
	if err != nil {
		e.tb.Fatal(err)
	}
	return container{Status: read("status"), Exit: exit, Labels: strings.Fields(read("labels")), Args: read("args")}, true
}

// labels lists the labels added to a service, as K=V.
func (e *engine) labels(service string) []string {
	body, err := os.ReadFile(filepath.Join(e.state, "services", service+".labels"))
	if err != nil {
		return nil
	}
	return strings.Fields(string(body))
}

// label is the last value a service's label was given, spaces and all, and
// whether the service has the label.
func (e *engine) label(service, key string) (string, bool) {
	e.tb.Helper()
	body, err := os.ReadFile(filepath.Join(e.state, "services", service+".labels"))
	if err != nil {
		return "", false
	}
	value, found := "", false
	for _, line := range strings.Split(string(body), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k == key {
			value, found = v, true
		}
	}
	return value, found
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

// programCommands are the commands of the program that run and runWith call by
// a name of one word, with the words of each.
var programCommands = map[string][]string{
	"status": {"status"}, "check": {"check"}, "values": {"values"}, "resume": {"resume"}, "unlock": {"unlock"},
	"lock": {"lock"}, "serves": {"serves"}, "stored-values": {"stored-values"},
}

// stage is a folder laid out as the deployer's image is: deploy/ holding the
// scripts a deploy runs and the program they ask, which are the real ones, and
// the files they read, which are stand-ins; and a scripts/ folder beside it.
type stage struct {
	tb     testing.TB
	root   string
	deploy string
	tmp    string
	home   string
	eng    *engine
}

// realScripts are the scripts a stage holds as they are in deploy/scripts/.
var realScripts = []string{
	"deploy", "deployer", "down", "order", "pull-images",
	"ask-registry", "ask-site", "poll", "environment-state", "upstream",
}

const stageRegistry = "registry.example.invalid/owner\n"

// stageDynamicDNS is the stage's dynamic DNS block, whose ZONE LABEL the
// deploy replaces with the stored zone and label.
const stageDynamicDNS = "# dynamic\ndynamic_dns {\n\tdomains {\n\t\tZONE LABEL\n\t}\n}\n"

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
	installProgram(tb, root)
	for name, body := range map[string]string{
		"registry":            stageRegistry,
		"Caddyfile":           "# a Caddyfile\n",
		"Dockerfile.caddy":    "FROM scratch\n# a caddy of this test\n",
		"dynamic-dns.manual":  "# manual\n",
		"dynamic-dns.dynamic": stageDynamicDNS,
		"hsts.local":          "# local hsts\n",
		"hsts.public":         "# public hsts\n",
		"postgres.yaml":       "",
		"stack.yaml":          "",
		"stack.local.yaml":    "",
		"stack.public.yaml":   "",
		"migrate.yaml":        "",
		"publish.yaml":        "",
		"public.env.example":  readExample(tb),
		"Dockerfile.upstream": readUpstreamList(tb),
	} {
		st.write("deploy/"+name, body, 0o644)
	}
	return st
}

// useRealStacks puts the real files of the public main stack
// in the stage, in place of the empty stand-ins a deploy's tests rely on.
func (st *stage) useRealStacks() {
	st.tb.Helper()
	for _, name := range []string{"postgres.yaml", "stack.yaml", "stack.public.yaml"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "deploy", name))
		if err != nil {
			st.tb.Fatal(err)
		}
		st.write("deploy/"+name, string(body), 0o644)
	}
}

func (st *stage) write(rel, body string, mode os.FileMode) {
	st.tb.Helper()
	path := filepath.Join(st.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		st.tb.Fatal(err)
	}
	// The program is a link to the test binary, which is not to be written.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		st.tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		st.tb.Fatal(err)
	}
}

// standInStatus puts bash code in the place of the program's status, and leaves
// it every other command.
func (st *stage) standInStatus(body string) {
	st.tb.Helper()
	st.write("deploy/deployer", "#!/bin/bash\nif [ \"$1\" = status ]; then\n"+body+"\nexit\nfi\nexec -a deployer '"+testBinary(st.tb)+"' \"$@\"\n", 0o755)
}

// runLock is the file that stands for local staging's run lock
// (scripts/staging-run-lock).
func (st *stage) runLock() string { return filepath.Join(st.tmp, "run.lock") }

// env is the environment a stage's scripts run in. The run lock of local
// staging is a file of the stage's own, never the machine's.
func (st *stage) env(extra ...string) []string {
	env := append([]string{"TMPDIR=" + st.tmp, "STAGING_RUN_LOCK=" + st.runLock()}, st.eng.env()...)
	return baseEnv(st.home, append(env, extra...)...)
}

// run runs a script of the stage's deploy/scripts/ folder from the stage's
// root, or the program in deploy/, for one of its commands.
func (st *stage) run(stdin, script string, args ...string) result {
	return st.runWith(nil, stdin, script, args...)
}

func (st *stage) runWith(extra []string, stdin, script string, args ...string) result {
	st.tb.Helper()
	if words, ok := programCommands[script]; ok {
		return run(st.deploy, st.env(extra...), stdin, filepath.Join(st.deploy, "deployer"), append(slices.Clone(words), args...)...)
	}
	return run(st.root, st.env(extra...), stdin, filepath.Join(st.deploy, "scripts", script), args...)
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

// caddyFiles are the files of a set in Caddy's volume, in the order the
// set's name is taken over them.
var caddyFiles = []string{"Caddyfile", "dynamic-dns", "hsts"}

// caddyFile is what the deploy writes as the file of a set for the
// differences, local or public, a public environment having the example's
// values: the dynamic DNS block with the example's zone and its host's label, since
// its SITE_DNS_RECORD is dynamic.
func (st *stage) caddyFile(file, differences string) string {
	st.tb.Helper()
	source := file
	switch {
	case file == "dynamic-dns" && differences == "public":
		source += ".dynamic"
	case file == "dynamic-dns":
		source += ".manual"
	case file != "Caddyfile":
		source += "." + differences
	}
	body, err := os.ReadFile(filepath.Join(st.deploy, source))
	if err != nil {
		st.tb.Fatal(err)
	}
	if source != "dynamic-dns.dynamic" {
		return string(body)
	}
	v := exampleValues(st.tb)
	label := strings.TrimSuffix(v["SITE_HOST"], "."+v["SITE_DNS_ZONE"])
	if v["SITE_HOST"] == v["SITE_DNS_ZONE"] {
		label = "@"
	}
	return strings.Replace(string(body), "ZONE LABEL", v["SITE_DNS_ZONE"]+" "+label, 1)
}

// caddySet is the name the deploy gives the stage's set of Caddy's files for
// the differences, local or public, a public environment having the
// example's values: a hash over each file's hash and name, as sha256sum
// lists them.
func (st *stage) caddySet(differences string) string {
	st.tb.Helper()
	var list strings.Builder
	for _, file := range caddyFiles {
		sum := sha256.Sum256([]byte(st.caddyFile(file, differences)))
		list.WriteString(hex.EncodeToString(sum[:]))
		list.WriteString("  " + file + "\n")
	}
	return hash12(list.String())
}

func readExample(tb testing.TB) string {
	tb.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "public.env.example"))
	if err != nil {
		tb.Fatal(err)
	}
	return string(body)
}

// readUpstreamList reads deploy/Dockerfile.upstream, the list a deploy takes
// its outside images from.
func readUpstreamList(tb testing.TB) string {
	tb.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "Dockerfile.upstream"))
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
	lockOf     = "nommie-%s_deploy-lock"
	valuesOf   = "nommie-%s_values"
	deployedOf = "nommie-%s_deployed"
)
