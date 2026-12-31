//go:build staging && release

package stagingcheck

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// wantDeployerFilesIn checks what the deployer's image holds: the program and
// the file that names the commit it deploys, no file of values and no folder of
// the secrets of development, though the checkout it was built from had both,
// and nothing that runs a script.
func wantDeployerFilesIn(t *testing.T, image string) {
	t.Helper()
	files := filesOf(t, image)
	for _, file := range []string{"/deploy/deployer", "/deploy/built-from"} {
		if !slices.Contains(files, file) {
			t.Errorf("%s does not hold %s", image, file)
		}
	}
	for _, file := range files {
		if strings.HasSuffix(file, ".env") || strings.HasSuffix(file, "/dev/secrets") {
			t.Errorf("%s holds a file of values or secrets: %s", image, file)
		}
		if slices.Contains([]string{"sh", "bash", "busybox", "cat"}, path.Base(file)) || strings.HasPrefix(file, "/deploy/scripts") {
			t.Errorf("%s holds a shell, cat or a script: %s", image, file)
		}
	}
}

// filesOf lists every path of an image, links and folders included. It is read
// from outside: the image has nothing to list it with.
func filesOf(t *testing.T, image string) []string {
	t.Helper()
	container := strings.TrimSpace(mustDocker(t, "create", image))
	defer func() { _, _ = docker(30*time.Second, "rm", container) }()
	archive := filepath.Join(t.TempDir(), "image.tar")
	if out, err := docker(2*time.Minute, "export", "--output", archive, container); err != nil {
		t.Fatalf("exporting %s: %v\n%s", image, err, out)
	}
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var files []string
	for r := tar.NewReader(f); ; {
		header, err := r.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatalf("reading the files of %s: %v", image, err)
		}
		files = append(files, path.Clean("/"+header.Name))
	}
}
