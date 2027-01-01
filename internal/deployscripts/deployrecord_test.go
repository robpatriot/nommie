package deployscripts_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// deployedPattern is the record of a deploy: one line, <UTC time> <version>
// <tag>, the time as the lock writes its own.
var deployedPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z) (\S+) (\S+)\n$`)

func deployerName(environment string) string { return "nommie-deployer:" + environment }

func (st *stage) deployedConfig(environment string) string {
	return fmt.Sprintf(deployedOf, environment)
}

// indexOfCall returns the index of the first call that begins with prefix and
// ends with suffix, or -1.
func indexOfCall(calls []string, prefix, suffix string) int {
	for i, call := range calls {
		if strings.HasPrefix(call, prefix) && strings.HasSuffix(call, suffix) {
			return i
		}
	}
	return -1
}

// Criterion 9, with 12: once the main stack has converged the deploy names its
// deployer's image nommie-deployer:<environment> and records what it deployed,
// for local as for any other environment.
func TestDeployNamesItsDeployerAndRecordsTheDeploy(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, environment string
		earlier           bool // whether there was a deploy before
		extra             []string
		want              string
	}{
		{"no version", "local", false, nil, "none"},
		{"a version", "check", true, []string{"DEPLOY_VERSION=v2027.3.1"}, "v2027.3.1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			environment := c.environment
			st := deployStage(t, environment)
			if c.earlier {
				st.eng.setImageName(deployerName(environment), "the-deployer-of-an-earlier-deploy")
				st.eng.addConfig(st.deployedConfig(environment), "2027-01-01T00:00:00Z v2027.1.1 oldtag\n")
			}
			begin := time.Now()
			res := st.deployRun(environment, c.extra...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			prefix := ""
			if environment != "local" {
				prefix = publicPrefix
			}
			if got, ok := st.eng.imageName(deployerName(environment)); !ok || got != prefix+"nommie-deployer:"+deployTag {
				t.Errorf("%s names %q (named: %v); want %s", deployerName(environment), got, ok, prefix+"nommie-deployer:"+deployTag)
			}
			record, ok := st.eng.config(st.deployedConfig(environment))
			m := deployedPattern.FindStringSubmatch(record)
			if !ok || m == nil {
				t.Fatalf("record %q (kept %v); want one line <UTC time> <version> <tag>", record, ok)
			}
			if m[2] != c.want || m[3] != deployTag {
				t.Errorf("record %q; want version %s and tag %s", record, c.want, deployTag)
			}
			at, err := time.Parse(time.RFC3339, m[1])
			if err != nil || at.Before(begin.Add(-time.Minute)) || at.After(time.Now().Add(time.Minute)) {
				t.Errorf("record time %q (%v); want the UTC time of the deploy", m[1], err)
			}
		})
	}
}
