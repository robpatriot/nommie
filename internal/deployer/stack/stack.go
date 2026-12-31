// Package stack reads what the commands need to know of a stack file: the
// secrets it names, and which setting of which service each stored value
// reaches, and the images the list of outside images
// names. It reads the form the files of deploy/ are written in, and not
// YAML at large.
package stack

import (
	"regexp"
	"slices"
	"strings"
)

// Secrets are the names of the secrets that the texts of stack files name,
// each once, in the order of their first appearance. The files name each
// under their top-level secrets: as ${STACK:?}_<name>.
func Secrets(files ...string) []string {
	var out []string
	for _, file := range files {
		inSecrets := false
		for line := range strings.Lines(file) {
			line = strings.TrimRight(line, " \t\r\n")
			if line != "" && line[0] >= 'a' && line[0] <= 'z' {
				inSecrets = strings.HasPrefix(line, "secrets:")
				continue
			}
			name, ok := strings.CutPrefix(strings.TrimLeft(line, " "), "name: ${STACK:?}_")
			if inSecrets && ok && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// Setting is where a stored value reaches a service: the service, the name of
// its environment variable, and the text around the value there.
type Setting struct {
	Service, Name string
	Before, After string
}

// Value is the stored value in what the setting holds, without the text
// around it. What does not have that text is given whole.
func (s Setting) Value(held string) string {
	if len(held) < len(s.Before)+len(s.After) || !strings.HasPrefix(held, s.Before) || !strings.HasSuffix(held, s.After) {
		return held
	}
	return held[len(s.Before) : len(held)-len(s.After)]
}

var (
	section = regexp.MustCompile(`^([a-z][a-z0-9_-]*):`)
	service = regexp.MustCompile(`^  ([a-z][a-z0-9_-]*):`)
	passes  = regexp.MustCompile(`^ +([A-Za-z_][A-Za-z0-9_]*): (.*)\$\{(SITE_[A-Za-z0-9_]+):?\?\}(.*)$`)
)

// Settings finds, for each SITE_ variable a stack file passes to a service as
// ${SITE_X:?} or ${SITE_X?} alone on its line, the first place it reaches.
func Settings(file string) map[string]Setting {
	out := map[string]Setting{}
	inServices, of := false, ""
	for line := range strings.Lines(file) {
		line = strings.TrimSuffix(line, "\n")
		if m := section.FindStringSubmatch(line); m != nil {
			inServices, of = m[1] == "services", ""
			continue
		}
		if !inServices {
			continue
		}
		if m := service.FindStringSubmatch(line); m != nil {
			of = m[1]
			continue
		}
		m := passes.FindStringSubmatch(line)
		if of == "" || m == nil {
			continue
		}
		if _, known := out[m[3]]; !known {
			out[m[3]] = Setting{Service: of, Name: m[1], Before: m[2], After: m[4]}
		}
	}
	return out
}

// Upstream finds the image, with its tag and digest, that the text of
// Dockerfile.upstream gives a name. The script deploy/scripts/upstream reads the
// same list.
func Upstream(list, name string) (image string, found bool) {
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if len(fields) >= 4 && fields[0] == "FROM" && fields[2] == "AS" && fields[3] == name {
			return fields[1], true
		}
	}
	return "", false
}
