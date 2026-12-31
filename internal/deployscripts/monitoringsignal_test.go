package deployscripts_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A closed terminal hangs up the program while logs are followed. `docker run`
// is killed and passes no signal on, so the program removes the container it
// started, and exits as a process ended by SIGHUP does.
func TestMonitoringLogsRemovesItsContainerOnHangup(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	// The stand-in runs no monitoring: this one finds a container of Loki, keeps
	// the name `run` gives its container and then follows until killed, lists
	// that container until it is removed, and records each removal.
	command := filepath.Join(st.eng.bin, "docker")
	if err := os.Rename(command, command+"-stand-in"); err != nil {
		t.Fatal(err)
	}
	wrapper := `#!/bin/bash
if [ "${1:-}" = ps ] && [[ "$*" == *service=loki* ]]; then echo loki-id; exit 0; fi
if [ "${1:-}" = ps ] && [[ "$*" == *name=nommie-run-* ]]; then
  if [ -e "$DOCKER_STATE/run-name" ] && [ ! -e "$DOCKER_STATE/removals" ]; then echo run-id; fi
  exit 0
fi
if [ "${1:-}" = run ]; then
  prev=
  for a in "$@"; do
    if [ "$prev" = --name ]; then name=$a; fi
    case "$a" in --name=*) name=${a#--name=} ;; esac
    prev=$a
  done
  printf '%s' "${name:-}" > "$DOCKER_STATE/run-name.part"
  mv "$DOCKER_STATE/run-name.part" "$DOCKER_STATE/run-name"
  exec sleep 30
fi
if [ "${1:-}" = rm ] || [ "${1:-} ${2:-}" = "container rm" ]; then echo "$*" >> "$DOCKER_STATE/removals"; exit 0; fi
exec "$0-stand-in" "$@"
`
	if err := os.WriteFile(command, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}

	b := st.startCommand(t, st.deploy, filepath.Join(st.deploy, "deployer"),
		"monitoring", "local", "logs", "backend", "--tail")
	// A shorter limit than the helper's: the stage's cleanup ends the whole
	// process group when it passes.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	b.ctx = ctx

	nameFile := filepath.Join(st.eng.state, "run-name")
	b.waitUntil(t, "docker run recorded its name", func() bool {
		_, err := os.Stat(nameFile)
		return err == nil
	})
	body, err := os.ReadFile(nameFile)
	if err != nil {
		t.Fatal(err)
	}
	name := string(body)
	if !strings.HasPrefix(name, "nommie-run-") {
		t.Fatalf("docker run was given the name %q; want one beginning nommie-run-", name)
	}

	// The program alone, not its group: `docker run` gets no signal of its own.
	if err := b.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	if code := b.wait(t); code != 129 {
		t.Errorf("exit %d, output %q; want 129", code, b.out.String())
	}

	removals, err := os.ReadFile(filepath.Join(st.eng.state, "removals"))
	if err != nil {
		t.Fatalf("no container was removed: %v; docker was called %q", err, st.eng.calls(""))
	}
	forced := slices.ContainsFunc(strings.Split(string(removals), "\n"), func(call string) bool {
		words := strings.Fields(call)
		return (slices.Contains(words, "--force") || slices.Contains(words, "-f")) &&
			(slices.Contains(words, name) || slices.Contains(words, "run-id"))
	})
	if !forced {
		t.Errorf("removals %q; want one with --force of %s or its id run-id", removals, name)
	}
}
