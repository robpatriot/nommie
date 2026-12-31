package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// down keeps the volumes, which hold the logs: nothing the program gives the
// docker command removes one.
func TestMonitoringDownRemovesNoVolume(t *testing.T) {
	t.Parallel()
	for _, environment := range []string{"local", "staging", "production"} {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			res := st.run("", "monitoring", environment, "down")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			project := "nommie-" + environment + "-monitoring"
			downs := 0
			for _, call := range st.eng.calls("") {
				words := strings.Fields(call)
				if len(words) == 0 {
					continue
				}
				if words[0] == "compose" && slices.Contains(words, "down") && slices.Contains(words, project) {
					downs++
				}
				if words[0] == "volume" || words[0] == "system" {
					t.Errorf("down ran %q", call)
				}
				for _, word := range words {
					shortWithV := strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--") && strings.Contains(word, "v")
					if shortWithV || strings.HasPrefix(word, "--volumes") {
						t.Errorf("down ran %q, with %s", call, word)
					}
				}
			}
			if downs != 1 {
				t.Errorf("docker was called %q; want one compose down of %s", st.eng.calls(""), project)
			}
		})
	}
}

// What follows logs is logcli's, the program's own flags included.
func TestMonitoringLogsPassesItsArgumentsOn(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	// The stand-in runs no monitoring: this one finds a container of Loki, and
	// keeps the arguments of `run` apart from each other.
	command := filepath.Join(st.eng.bin, "docker")
	if err := os.Rename(command, command+"-stand-in"); err != nil {
		t.Fatal(err)
	}
	wrapper := `#!/bin/bash
if [ "${1:-}" = ps ] && [[ "$*" == *service=loki* ]]; then echo loki-id; exit 0; fi
if [ "${1:-}" = run ]; then printf '%s\0' "$@" > "$DOCKER_STATE/run-args"; fi
exec "$0-stand-in" "$@"
`
	if err := os.WriteFile(command, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}

	const query = `{service="backend"} |= "a b"`
	flags := []string{
		"--since", "1h", "--help", "-h", "--volumes", "two words", "", "logs", "--output=jsonl", "--tail",
	}
	res := st.run("", "monitoring", append([]string{"local", "logs", query}, flags...)...)
	if res.code != 0 || res.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and nothing from the program itself", res.code, res.stdout, res.stderr)
	}
	body, err := os.ReadFile(filepath.Join(st.eng.state, "run-args"))
	if err != nil {
		t.Fatalf("docker run was not called: %v", err)
	}
	args := strings.Split(strings.TrimSuffix(string(body), "\x00"), "\x00")
	at := slices.Index(args, "query")
	if at < 0 {
		t.Fatalf("docker run %q has no query", args)
	}
	if got, want := args[at+1:], append([]string{query}, flags...); !slices.Equal(got, want) {
		t.Errorf("logcli query was given %q; want %q", got, want)
	}
}
