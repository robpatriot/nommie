package deployscripts_test

import (
	"encoding/json"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

type job struct {
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	Conclusion *string `json:"conclusion"`
}

func done(name, conclusion string) job {
	return job{Name: name, Status: "completed", Conclusion: &conclusion}
}

func pending(name, status string) job { return job{Name: name, Status: status} }

func jobsAnswer(t testing.TB, jobs []job) string {
	t.Helper()
	if jobs == nil {
		jobs = []job{}
	}
	body, err := json.Marshal(map[string]any{"total_count": len(jobs), "jobs": jobs})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func verdict(t testing.TB, dir, stdin string) result {
	t.Helper()
	return run(dir, baseEnv(dir), stdin, dir+"/deploy/ci-verdict")
}

func verdictDir(t testing.TB) string {
	dir := t.TempDir()
	installScript(t, dir, "ci-verdict")
	return dir
}

// Criterion 10.
func TestCIVerdictAllPassedExitsZero(t *testing.T) {
	dir := verdictDir(t)
	res := verdict(t, dir, jobsAnswer(t, []job{
		done("staging", "success"), done("release-test", "success"), done("lint", "success"),
	}))
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
}

func TestCIVerdictRefusals(t *testing.T) {
	dir := verdictDir(t)
	cases := []struct {
		name  string
		jobs  []job
		stdin string // used instead of jobs when set
		want  []string
	}{
		{name: "no jobs", jobs: nil},
		{name: "not JSON", stdin: "not json"},
		{name: "empty input", stdin: ""},
		{name: "no staging job", jobs: []job{done("release-test", "success")}, want: []string{"staging"}},
		{name: "no release-test job", jobs: []job{done("staging", "success")}, want: []string{"release-test"}},
		{name: "still running", want: []string{"running"}, jobs: []job{
			done("staging", "success"), pending("release-test", "in_progress"),
		}},
		{name: "queued", want: []string{"running"}, jobs: []job{
			done("staging", "success"), pending("release-test", "queued"),
		}},
		{name: "failed", want: []string{"release-test"}, jobs: []job{
			done("staging", "success"), done("release-test", "failure"),
		}},
		{name: "cancelled", want: []string{"staging"}, jobs: []job{
			done("staging", "cancelled"), done("release-test", "success"),
		}},
		{name: "failed names every failure", want: []string{"staging", "release-test", "lint"}, jobs: []job{
			done("staging", "failure"), done("release-test", "cancelled"), done("lint", "failure"), done("web", "success"),
		}},
		{name: "failed while another still runs", want: []string{"lint"}, jobs: []job{
			done("staging", "success"), pending("release-test", "in_progress"), done("lint", "failure"),
		}},
		{name: "release-test skipped means documents alone", want: []string{"documents"}, jobs: []job{
			done("staging", "success"), done("release-test", "skipped"),
		}},
		{name: "another job skipped", jobs: []job{
			done("staging", "success"), done("release-test", "success"), done("web", "skipped"),
		}},
		{name: "neutral", jobs: []job{done("staging", "success"), done("release-test", "neutral")}},
		{name: "timed out", want: []string{"release-test"}, jobs: []job{
			done("staging", "success"), done("release-test", "timed_out"),
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stdin := c.stdin
			if stdin == "" && c.name != "empty input" && c.name != "not JSON" {
				stdin = jobsAnswer(t, c.jobs)
			}
			res := verdict(t, dir, stdin)
			if res.code != 1 {
				t.Fatalf("exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			if strings.TrimSpace(res.stderr) == "" {
				t.Error("no reason on standard error")
			}
			for _, w := range c.want {
				if !strings.Contains(res.stderr, w) {
					t.Errorf("stderr %q does not mention %q", res.stderr, w)
				}
			}
		})
	}
}

// A job that failed is named, and CI is not called still running while
// another job has failed.
func TestCIVerdictRunningIsSaidOnlyWhenNoneFailed(t *testing.T) {
	dir := verdictDir(t)
	res := verdict(t, dir, jobsAnswer(t, []job{
		done("staging", "failure"), pending("release-test", "in_progress"),
	}))
	if res.code != 1 || strings.Contains(res.stderr, "still running") {
		t.Errorf("exit %d, stderr %q; want 1 without 'still running'", res.code, res.stderr)
	}
}

// Criteria 10 and 11 over generated runs: exit 0 exactly when the answer has
// a job, has staging and release-test, and every job completed successfully.
func TestCIVerdictProperty(t *testing.T) {
	dir := verdictDir(t)
	conclusions := []string{"success", "success", "success", "failure", "cancelled", "skipped", "neutral", "timed_out"}
	rapid.Check(t, func(rt *rapid.T) {
		var names []string
		if rapid.Bool().Draw(rt, "staging") {
			names = append(names, "staging")
		}
		if rapid.Bool().Draw(rt, "release-test") {
			names = append(names, "release-test")
		}
		for i := range rapid.IntRange(0, 3).Draw(rt, "extras") {
			names = append(names, "extra "+string(rune('a'+i)))
		}
		var jobs []job
		allGood := len(names) > 0
		for _, n := range names {
			status := rapid.SampledFrom([]string{"completed", "completed", "completed", "in_progress", "queued"}).Draw(rt, "status "+n)
			if status != "completed" {
				jobs = append(jobs, pending(n, status))
				allGood = false
				continue
			}
			c := rapid.SampledFrom(conclusions).Draw(rt, "conclusion "+n)
			jobs = append(jobs, done(n, c))
			allGood = allGood && c == "success"
		}
		has := func(want string) bool {
			for _, n := range names {
				if n == want {
					return true
				}
			}
			return false
		}
		want := 1
		if allGood && has("staging") && has("release-test") {
			want = 0
		}
		body, err := json.Marshal(map[string]any{"jobs": jobs})
		if err != nil {
			rt.Fatal(err)
		}
		if jobs == nil {
			body = []byte(`{"jobs":[]}`)
		}
		res := verdict(t, dir, string(body))
		if res.code != want {
			rt.Fatalf("%s: exit %d, stderr %q; want %d", body, res.code, res.stderr, want)
		}
		if want == 1 && strings.TrimSpace(res.stderr) == "" {
			rt.Fatalf("%s: refused without a reason", body)
		}
	})
}
