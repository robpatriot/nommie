package deployscripts_test

import (
	"fmt"
	"strings"
	"testing"
)

// statusKeyValues lists the keys of the lines of a status, in order, and their
// values.
func statusKeyValues(stdout string) (keys []string, values map[string]string) {
	values = map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		key, value, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		keys = append(keys, key)
		if _, seen := values[key]; !seen {
			values[key] = value
		}
	}
	return keys, values
}

// Criterion 18: the line last deployed follows version, and says what the
// record of the last deploy holds, none when there is none and unknown when
// the swarm cannot be asked.
func TestStatusLastDeployed(t *testing.T) {
	t.Parallel()
	const at = "2027-03-01T10:20:30Z"
	record := fmt.Sprintf(deployedOf, plEnv)
	cases := []struct {
		name  string
		setup func(p *pollStage)
		want  string
	}{
		{"a record", func(p *pollStage) { p.eng.addConfig(record, at+" v2027.3.1 abc123\n") }, "v2027.3.1 (abc123) at " + at},
		{"a record of a candidate", func(p *pollStage) { p.eng.addConfig(record, at+" v2027.3.2-rc.1 def456\n") }, "v2027.3.2-rc.1 (def456) at " + at},
		{"a record of no version", func(p *pollStage) { p.eng.addConfig(record, at+" none "+wholeCommit+"\n") }, "none (" + wholeCommit + ") at " + at},
		{"a record of an unknown version", func(p *pollStage) { p.eng.addConfig(record, at+" unknown abc123\n") }, "unknown (abc123) at " + at},
		{"no record", func(p *pollStage) {}, "none"},
		{"the record of another environment", func(p *pollStage) {
			p.eng.addConfig(fmt.Sprintf(deployedOf, "other"), at+" v2027.3.1 abc123\n")
		}, "none"},
		{"Docker cannot list configs", func(p *pollStage) {
			p.eng.addConfig(record, at+" v2027.3.1 abc123\n")
			p.eng.set("DOCKER_FAIL", "config:ls")
		}, "unknown"},
		{"Docker cannot inspect the config", func(p *pollStage) {
			p.eng.addConfig(record, at+" v2027.3.1 abc123\n")
			p.eng.set("DOCKER_FAIL", "config:inspect")
		}, "unknown"},
		{"there is no swarm", func(p *pollStage) {
			p.eng.addConfig(record, at+" v2027.3.1 abc123\n")
			p.eng.set("DOCKER_NO_SWARM", "1")
		}, "unknown"},
		{"the site is down", func(p *pollStage) {
			p.eng.addConfig(record, at+" v2027.3.1 abc123\n")
			p.eng.set("DOCKER_SERVICES", "kept")
			p.eng.removeService(plBackend)
		}, "v2027.3.1 (abc123) at " + at},
		{"a record and a version label that differ", func(p *pollStage) {
			p.eng.addConfig(record, at+" v2027.3.1 abc123\n")
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=v2027.2.1")
		}, "v2027.3.1 (abc123) at " + at},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newStatusStage(t)
			c.setup(p)
			res := p.status()
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			keys, values := statusKeyValues(res.stdout)
			if got := values["last deployed"]; got != c.want {
				t.Errorf("last deployed %q; want %q\n%s", got, c.want, res.stdout)
			}
			idx := -1
			for i, key := range keys {
				if key == "version" {
					idx = i
				}
			}
			if idx < 0 || idx+1 >= len(keys) || keys[idx+1] != "last deployed" {
				t.Errorf("lines %v; want last deployed straight after version", keys)
			}
			p.wantOnlyLooked(t)
		})
	}
	t.Run("local", func(t *testing.T) {
		p := newStatusStage(t)
		p.eng.addConfig(fmt.Sprintf(deployedOf, "local"), at+" v2027.3.1 abc123\n")
		res := p.run("", "status", "local")
		if res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		_, values := statusKeyValues(res.stdout)
		if got, want := values["last deployed"], "v2027.3.1 (abc123) at "+at; got != want {
			t.Errorf("last deployed %q; want %q", got, want)
		}
	})
}
