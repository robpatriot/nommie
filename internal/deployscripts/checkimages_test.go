package deployscripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// These tests run a copy of scripts/check-images and of the files it reads,
// with one thing changed.

const ciDigest = "@sha256:0000000000000000000000000000000000000000000000000000000000000000"

// ciTree is a copy of the script, deploy/, dev/, go.mod and .nvmrc, with an
// ignore file that holds no entry, and a docker on PATH that records any call:
// the check needs none.
type ciTree struct {
	root, bin, dockerLog string
}

func newCITree(t *testing.T) *ciTree {
	t.Helper()
	c := &ciTree{root: t.TempDir(), bin: t.TempDir()}
	c.dockerLog = filepath.Join(c.bin, "docker.log")
	for _, folder := range []string{"deploy", "dev"} {
		copyTree(t, filepath.Join(repoRoot(t), folder), filepath.Join(c.root, folder))
	}
	for _, name := range []string{"scripts/check-images", "go.mod", ".nvmrc"} {
		writeFile(t, filepath.Join(c.root, name), readFile(t, filepath.Join(repoRoot(t), name)))
	}
	if err := os.Chmod(filepath.Join(c.root, "scripts", "check-images"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(c.bin, "docker"), "#!/bin/sh\necho \"$*\" >>'"+c.dockerLog+"'\nexit 99\n")
	if err := os.Chmod(filepath.Join(c.bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	installGo(t, c.bin)
	writeFile(t, filepath.Join(c.root, ciIgnore), "vulnerabilities: []\n")
	return c
}

func (c *ciTree) read(t testing.TB, rel string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(c.root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func (c *ciTree) put(t testing.TB, rel, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.root, rel), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// replace changes every match of pattern in a file, which must have one.
func (c *ciTree) replace(t testing.TB, rel, pattern, to string) {
	t.Helper()
	re := regexp.MustCompile(pattern)
	body := c.read(t, rel)
	if !re.MatchString(body) {
		t.Fatalf("%s holds nothing like %s", rel, pattern)
	}
	c.put(t, rel, re.ReplaceAllString(body, to))
}

func (c *ciTree) check() result {
	env := baseEnv(c.root, "PATH="+c.bin+":"+os.Getenv("PATH"))
	return run(c.root, env, "", filepath.Join(c.root, "scripts", "check-images"))
}

func (c *ciTree) passes(t *testing.T) {
	t.Helper()
	if res := c.check(); res.code != 0 {
		t.Errorf("exit %d, want 0; stderr %q", res.code, res.stderr)
	}
}

// fails wants exit 1 and each of names in what is printed.
func (c *ciTree) fails(t *testing.T, names ...string) {
	t.Helper()
	res := c.check()
	if res.code != 1 {
		t.Errorf("exit %d, want 1; output %q", res.code, output(res))
	}
	for _, name := range names {
		if !strings.Contains(output(res), name) {
			t.Errorf("output %q does not name %q", output(res), name)
		}
	}
}

// The check passes on the tree as it is, its own ignore file included, and
// asks Docker nothing.
func TestCheckImagesPassesOnTheTree(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	c.put(t, ciIgnore, readFile(t, filepath.Join(repoRoot(t), ciIgnore)))
	c.passes(t)
	if calls, err := os.ReadFile(c.dockerLog); err == nil {
		t.Errorf("docker was called: %s", calls)
	}
}

func TestCheckImagesReadsEveryFormOfFrom(t *testing.T) {
	t.Parallel()
	pinned := "alpine:3.20" + ciDigest
	for _, tc := range []struct {
		name, body string
		passes     bool
	}{
		{"a platform", "FROM --platform=$BUILDPLATFORM " + pinned + "\n", true},
		{"a stage built on", "FROM " + pinned + " AS base\nRUN true\nFROM base AS other\nFROM other\n", true},
		{"a tag alone", "FROM alpine:3.20\n", false},
		{"a digest alone", "FROM alpine" + ciDigest + "\n", false},
		{"a later line", "FROM " + pinned + " AS base\nFROM alpine:3.20\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCITree(t)
			c.put(t, "deploy/Dockerfile.added", tc.body)
			if tc.passes {
				c.passes(t)
			} else {
				c.fails(t, "deploy/Dockerfile.added")
			}
		})
	}
}

// ciSetGo gives go.mod's go line a version, and each golang image another.
func ciSetGo(t testing.TB, c *ciTree, line, image string) {
	t.Helper()
	c.replace(t, "go.mod", `(?m)^go \S+$`, "go "+line)
	files, err := filepath.Glob(filepath.Join(c.root, "deploy", "Dockerfile.*"))
	if err != nil {
		t.Fatal(err)
	}
	changed := false
	for _, path := range files {
		rel := "deploy/" + filepath.Base(path)
		if regexp.MustCompile(`(?m)^FROM golang:`).MatchString(c.read(t, rel)) {
			c.replace(t, rel, `(?m)^(FROM golang:)[^@\s]+`, "${1}"+image)
			changed = true
		}
	}
	if !changed {
		t.Fatal("no Dockerfile is built on golang")
	}
}

// An image of a YAML file is one variable ending in _IMAGE, or
// one of this project's own.
func TestCheckImagesImageValues(t *testing.T) {
	t.Parallel()
	const file = "deploy/added.yaml"
	for _, tc := range []struct {
		line   string
		passes bool
	}{
		{`    image: ${POSTGRES_IMAGE:?}`, true},
		{`    image: ${IMAGE_PREFIX?}nommie-caddy:${CADDY_TAG:?}`, true},
		{`    image: postgres:18.7`, false},
		{`    image: ${POSTGRES_IMAGE:-postgres:18.7}`, false},
		{`    image: ghcr.io/other/nommie-backend:1`, false},
	} {
		t.Run(tc.line, func(t *testing.T) {
			t.Parallel()
			c := newCITree(t)
			c.put(t, file, "services:\n  one:\n"+tc.line+"\n")
			if tc.passes {
				c.passes(t)
			} else {
				c.fails(t, file)
			}
		})
	}
}

// Every fault is reported, not only the first.
func TestCheckImagesReportsEveryFault(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	ciSetGo(t, c, "1.99.0", "1.98.0")
	c.put(t, ".nvmrc", "99\n")
	c.put(t, "deploy/Dockerfile.added", "FROM alpine:1\nFROM busybox:2\n")
	c.replace(t, "deploy/Dockerfile.caddy", `FROM caddy:[0-9.]+-builder`, "FROM caddy:2.99.0-builder")
	c.replace(t, "deploy/Dockerfile.upstream", `grafana/loki:[0-9.]+`, "grafana/loki:3.99.0")
	c.put(t, "deploy/added.yaml", "services:\n  a:\n    image: redis:7\n  b:\n    image: nginx:1\n")
	first, second := ciGood("CVE-2026-1111"), ciGood("CVE-2026-2222")
	first.statement, second.paths = "", nil
	c.put(t, ciIgnore, ciFile(first, second))
	c.fails(t, ciIgnore, "CVE-2026-1111", "CVE-2026-2222",
		"alpine:1", "busybox:2", "deploy/Dockerfile.added",
		"go.mod",
		"deploy/Dockerfile.frontend",
		"deploy/Dockerfile.caddy",
		"deploy/Dockerfile.upstream",
		"deploy/added.yaml", "redis:7", "nginx:1")
}

// Development's Postgres is the version that ships, so its Compose file names
// no image of its own either.
func TestCheckImagesReadsTheDevelopmentComposeFile(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	c.replace(t, "dev/compose.yaml", `image: \S+`, "image: postgres:18")
	c.fails(t, "dev/compose.yaml", "postgres:18")
}
