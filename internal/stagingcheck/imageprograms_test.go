//go:build staging

package stagingcheck

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// dockerStdout runs docker and returns its standard output alone, byte for
// byte: what it prints on standard error would spoil a tar stream.
func dockerStdout(t *testing.T, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stderr = &stderr
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return out
}

// The images have no shell, so their files are read from a container that is
// made and never started.
func TestImagesHoldTheirProgramsAlone(t *testing.T) {
	tag := backendTag(t)
	for _, tc := range []struct {
		image    string
		programs []string
	}{
		{"nommie-backend", []string{"healthcheck", "migrate", "server"}},
		{"nommie-fakeidp", []string{"fakeidp"}},
	} {
		t.Run(tc.image, func(t *testing.T) {
			id := strings.TrimSpace(string(dockerStdout(t, "create", "--pull", "never", "--network", "none", tc.image+":"+tag)))
			t.Cleanup(func() { mustDocker(t, "rm", "--volumes", id) })

			archive := tar.NewReader(bytes.NewReader(dockerStdout(t, "cp", id+":/usr/local/bin", "-")))
			var found []string
			for {
				h, err := archive.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("reading /usr/local/bin: %v", err)
				}
				// The archive's names begin with the folder's own.
				name := strings.TrimPrefix(h.Name, "bin/")
				if name == "" {
					continue
				}
				found = append(found, name)
				if h.Typeflag != tar.TypeReg {
					t.Errorf("%s is of type %q, want a regular file", name, h.Typeflag)
				}
				if h.Uid != 0 || h.Gid != 0 {
					t.Errorf("%s is owned by %d:%d, want 0:0", name, h.Uid, h.Gid)
				}
				if mode := h.Mode & 0o7777; mode != 0o755 {
					t.Errorf("%s has mode %04o, want 0755", name, mode)
				}
			}
			slices.Sort(found)
			if !slices.Equal(found, tc.programs) {
				t.Errorf("/usr/local/bin holds %q, want %q", found, tc.programs)
			}
		})
	}
}
