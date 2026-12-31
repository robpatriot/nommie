package deployscripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pgregory.net/rapid"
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

var ciPinnedFrom = regexp.MustCompile(`(?m)^FROM (\S+?)(:[A-Za-z0-9_.-]+)(@sha256:[0-9a-f]{64})`)

// Criterion 8: taking the tag or the digest from any FROM line that has them
// fails, naming the file.
func TestCheckImagesWantsTagAndDigestOnEveryFrom(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join(repoRoot(t), "deploy", "Dockerfile.*"))
	if err != nil {
		t.Fatal(err)
	}
	changed := 0
	for _, path := range files {
		if strings.HasSuffix(path, ".dockerignore") {
			continue
		}
		rel := "deploy/" + filepath.Base(path)
		for _, m := range ciPinnedFrom.FindAllStringSubmatch(readFile(t, path), -1) {
			for what, to := range map[string]string{"tag": m[1] + m[3], "digest": m[1] + m[2]} {
				changed++
				t.Run(rel+" "+m[1]+m[2]+" without its "+what, func(t *testing.T) {
					t.Parallel()
					c := newCITree(t)
					c.put(t, rel, strings.Replace(c.read(t, rel), m[0], "FROM "+to, 1))
					c.fails(t, rel)
				})
			}
		}
	}
	if changed == 0 {
		t.Fatal("no FROM line with a tag and a digest was found")
	}
}

func TestCheckImagesReadsEveryFormOfFrom(t *testing.T) {
	t.Parallel()
	pinned := "alpine:3.20" + ciDigest
	for _, tc := range []struct {
		name, body string
		passes     bool
	}{
		{"pinned", "FROM " + pinned + "\n", true},
		{"a registry with a port", "FROM localhost:5000/alpine:3" + ciDigest + "\n", true},
		{"a platform", "FROM --platform=$BUILDPLATFORM " + pinned + "\n", true},
		{"a stage built on", "FROM " + pinned + " AS base\nRUN true\nFROM base AS other\nFROM other\n", true},
		{"neither", "FROM alpine\n", false},
		{"a tag alone", "FROM alpine:3.20\n", false},
		{"a digest alone", "FROM alpine" + ciDigest + "\n", false},
		{"a port is no tag", "FROM localhost:5000/alpine" + ciDigest + "\n", false},
		{"a short digest", "FROM alpine:3.20@sha256:" + strings.Repeat("a", 63) + "\n", false},
		{"a long digest", "FROM alpine:3.20@sha256:" + strings.Repeat("a", 65) + "\n", false},
		{"a digest not of hex", "FROM alpine:3.20@sha256:" + strings.Repeat("g", 64) + "\n", false},
		{"a later line", "FROM " + pinned + " AS base\nFROM alpine:3.20\n", false},
		{"a platform and no digest", "FROM --platform=linux/amd64 alpine:3.20\n", false},
		{"in small letters", "from alpine:3.20\n", false},
		{"a variable", "ARG BASE\nFROM ${BASE}\n", false},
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

// Criterion 8 for any reference: it passes only with both a tag and a digest.
func TestCheckImagesAnyReference(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	rapid.Check(t, func(rt *rapid.T) {
		ref := rapid.SampledFrom([]string{"", "localhost:5000/", "ghcr.io/", "registry.example.test:443/a/"}).Draw(rt, "registry") +
			rapid.StringMatching(`[a-z]{2,6}`).Draw(rt, "name") + "x"
		tagged := rapid.Bool().Draw(rt, "tagged")
		if tagged {
			ref += ":" + rapid.StringMatching(`v?[0-9]{1,2}(\.[0-9]{1,2}){0,2}(-slim)?`).Draw(rt, "tag")
		}
		pinned := rapid.Bool().Draw(rt, "pinned")
		if pinned {
			ref += "@sha256:" + rapid.StringMatching(`[0-9a-f]{64}`).Draw(rt, "digest")
		}
		c.put(t, "deploy/Dockerfile.added", "FROM "+ref+"\n")
		want := 1
		if tagged && pinned {
			want = 0
		}
		if res := c.check(); res.code != want {
			rt.Fatalf("FROM %s: exit %d, want %d; output %q", ref, res.code, want, output(res))
		}
	})
}

// ciSetGo gives go.mod's go line a version, and each golang image another.
func ciSetGo(t testing.TB, c *ciTree, line, image string) []string {
	t.Helper()
	c.replace(t, "go.mod", `(?m)^go \S+$`, "go "+line)
	files, err := filepath.Glob(filepath.Join(c.root, "deploy", "Dockerfile.*"))
	if err != nil {
		t.Fatal(err)
	}
	var golang []string
	for _, path := range files {
		rel := "deploy/" + filepath.Base(path)
		if regexp.MustCompile(`(?m)^FROM golang:`).MatchString(c.read(t, rel)) {
			c.replace(t, rel, `(?m)^(FROM golang:)[^@\s]+`, "${1}"+image)
			golang = append(golang, rel)
		}
	}
	if len(golang) == 0 {
		t.Fatal("no Dockerfile is built on golang")
	}
	return golang
}

// Criterion 9: a golang image's version is exactly go.mod's.
func TestCheckImagesGoVersion(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	versions := []string{"1.27.1", "1.27.10", "1.27.0", "1.27", "1.2.1", "2.27.1", "1.28.1"}
	rapid.Check(t, func(rt *rapid.T) {
		line := rapid.SampledFrom(versions).Draw(rt, "go.mod")
		image := rapid.SampledFrom(versions).Draw(rt, "image")
		variant := rapid.SampledFrom([]string{"", "-trixie", "-alpine3.22"}).Draw(rt, "variant")
		files := ciSetGo(t, c, line, image+variant)
		res := c.check()
		if line == image {
			if res.code != 0 {
				rt.Fatalf("go %s, golang:%s: exit %d; output %q", line, image+variant, res.code, output(res))
			}
			return
		}
		if res.code != 1 {
			rt.Fatalf("go %s, golang:%s: exit %d, want 1; output %q", line, image+variant, res.code, output(res))
		}
		for _, name := range append(files, "go.mod") {
			if !strings.Contains(output(res), name) {
				rt.Fatalf("go %s, golang:%s: output %q does not name %s", line, image+variant, output(res), name)
			}
		}
	})
}

// Criterion 10: a node image's major version is .nvmrc's, whatever follows it.
func TestCheckImagesNodeMajor(t *testing.T) {
	t.Parallel()
	c := newCITree(t)
	const rel = "deploy/Dockerfile.frontend"
	rapid.Check(t, func(rt *rapid.T) {
		majors := []string{"2", "24", "26", "260"}
		wanted := rapid.SampledFrom(majors).Draw(rt, ".nvmrc")
		nvmrc := rapid.SampledFrom([]string{"", "v"}).Draw(rt, "v") + wanted +
			rapid.SampledFrom([]string{"", ".4.1", ".0.0"}).Draw(rt, "nvmrc rest")
		major := rapid.SampledFrom(majors).Draw(rt, "image")
		tag := major + rapid.SampledFrom([]string{"", "-slim", ".9.2", ".9.2-trixie-slim"}).Draw(rt, "image rest")
		c.put(t, ".nvmrc", nvmrc+"\n")
		c.replace(t, rel, `(?m)^(FROM node:)[^@\s]+`, "${1}"+tag)
		res := c.check()
		if major == wanted {
			if res.code != 0 {
				rt.Fatalf(".nvmrc %s, node:%s: exit %d; output %q", nvmrc, tag, res.code, output(res))
			}
		} else if res.code != 1 || !strings.Contains(output(res), rel) {
			rt.Fatalf(".nvmrc %s, node:%s: exit %d, want 1 naming %s; output %q", nvmrc, tag, res.code, rel, output(res))
		}
	})
}

// Criterion 11: Caddy's two images are of one version, and so are Loki and
// logcli.
func TestCheckImagesPairsOfOneVersion(t *testing.T) {
	t.Parallel()
	const caddy, list = "deploy/Dockerfile.caddy", "deploy/Dockerfile.upstream"
	for _, tc := range []struct {
		name, file, pattern, to string
		passes                  bool
	}{
		{"Caddy's builder ahead", caddy, `FROM caddy:[0-9.]+-builder`, "FROM caddy:2.99.0-builder", false},
		{"Caddy's runner ahead", caddy, `FROM caddy:[0-9.]+@`, "FROM caddy:2.99.0@", false},
		{"both Caddys newer", caddy, `FROM caddy:[0-9.]+`, "FROM caddy:2.99.0", true},
		{"Loki ahead", list, `grafana/loki:[0-9.]+`, "grafana/loki:3.99.0", false},
		{"logcli ahead", list, `grafana/logcli:[0-9.]+`, "grafana/logcli:3.99.0", false},
		{"both Loki and logcli newer", list, `(grafana/(loki|logcli)):[0-9.]+`, "${1}:3.99.0", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCITree(t)
			c.replace(t, tc.file, tc.pattern, tc.to)
			if tc.passes {
				c.passes(t)
			} else {
				c.fails(t, tc.file)
			}
		})
	}
}

// Criterion 12: an image of a YAML file is one variable ending in _IMAGE, or
// one of this project's own.
func TestCheckImagesImageValues(t *testing.T) {
	t.Parallel()
	const file = "deploy/added.yaml"
	for _, tc := range []struct {
		line   string
		passes bool
	}{
		{`    image: ${POSTGRES_IMAGE:?}`, true},
		{`    image: ${SOME_OTHER_IMAGE:?}`, true},
		{`    image: "${POSTGRES_IMAGE:?}"`, true},
		{`    image: nommie-backend:${IMAGE_TAG:?}`, true},
		{`    image: ${IMAGE_PREFIX?}nommie-caddy:${CADDY_TAG:?}`, true},
		{`    # image: postgres:18.7`, true},
		{`    image: postgres:18.7`, false},
		{`    image: postgres:${TAG}`, false},
		{`    image: postgres`, false},
		{`    image: "postgres:18.7"`, false},
		{`    image: 'postgres:18.7'`, false},
		{`    image: postgres:18.7 # pinned elsewhere`, false},
		{`    image: postgres:18.7` + ciDigest, false},
		{`    image: ${IMAGE}`, false},
		{`    image: ${POSTGRES_TAG:?}`, false},
		{`    image: ${POSTGRES_IMAGE:-postgres:18.7}`, false},
		{`    image: ${POSTGRES_IMAGE:?}:18.7`, false},
		{`    image: docker.io/${POSTGRES_IMAGE:?}`, false},
		{`    image: ${REGISTRY?}${POSTGRES_IMAGE:?}`, false},
		{`    image: ${IMAGE_PREFIX?}postgres:18.7`, false},
		{`    image: ghcr.io/other/nommie-backend:1`, false},
		{`    image: not-nommie-backend:1`, false},
		{"  other: {image: postgres:18.7}", false},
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
	for _, image := range []string{"postgres:18", "${POSTGRES_IMAGE:-postgres:18}"} {
		t.Run(image, func(t *testing.T) {
			t.Parallel()
			c := newCITree(t)
			c.replace(t, "dev/compose.yaml", `image: \S+`, "image: "+strings.ReplaceAll(image, "$", "$$"))
			c.fails(t, "dev/compose.yaml", image)
		})
	}
}
