// Package schema reads the record of which versions a build's schema serves,
// and says whether a deploy may leave that schema to the backends that run
// on it. A deploy and the poller both ask it, so that the two never disagree.
package schema

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Record says which backends the schema of the build Tag serves: every one
// whose commit time is at or after BoundaryTime. scripts/schema-record says
// how the boundary was found and why it is no older.
type Record struct {
	Tag          string
	CommitTime   int64
	BoundaryTime int64
	// BoundaryName is the version at the boundary, "all" when every earlier
	// one is served and "none" when none is.
	BoundaryName string
	Reason       Reason
	// TagsAsHeld says that the boundary was found from the tags a checkout
	// held, and not from origin's.
	TagsAsHeld bool
}

// Reason is why the boundary is no older.
type Reason string

const (
	FirstMigration Reason = "first-migration"
	Removal        Reason = "removal"
	Limit          Reason = "limit"
	History        Reason = "history"
)

var recordForm = regexp.MustCompile(`^([^ ]+) ([0-9]+) ([0-9]+) ([^ ]+) (first-migration|removal|limit|history) (yes|no)$`)

// ParseRecord reads a record from a line: "<tag> <commit time> <boundary
// time> <boundary name> <reason> <yes|no>". It reports false for a line that
// is not a whole record.
func ParseRecord(line string) (Record, bool) {
	m := recordForm.FindStringSubmatch(line)
	if m == nil {
		return Record{}, false
	}
	commit, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return Record{}, false
	}
	boundary, err := strconv.ParseInt(m[3], 10, 64)
	if err != nil {
		return Record{}, false
	}
	return Record{
		Tag: m[1], CommitTime: commit, BoundaryTime: boundary,
		BoundaryName: m[4], Reason: Reason(m[5]), TagsAsHeld: m[6] == "yes",
	}, true
}

// String is the line ParseRecord reads.
func (r Record) String() string {
	held := "no"
	if r.TagsAsHeld {
		held = "yes"
	}
	return fmt.Sprintf("%s %d %d %s %s %s", r.Tag, r.CommitTime, r.BoundaryTime, r.BoundaryName, r.Reason, held)
}

// Summary says in words which versions the schema serves.
func (r Record) Summary() string {
	var out string
	switch {
	case r.BoundaryTime == 0:
		out = r.Tag + " serves every earlier version"
	case r.BoundaryName == "none":
		out = r.Tag + " serves no earlier version"
	default:
		out = fmt.Sprintf("%s serves back to %s (%s)", r.Tag, r.BoundaryName, at(r.BoundaryTime))
	}
	if r.TagsAsHeld {
		out += " (tags as held)"
	}
	return out
}

// Backend is a backend's build, by its image's tag and commit time.
type Backend struct {
	Tag        string
	CommitTime int64
}

// ParseBackend reads "<tag> <commit time>".
func ParseBackend(line string) (Backend, bool) {
	tag, commit, ok := strings.Cut(line, " ")
	if !ok || tag == "" || commit == "" || strings.Trim(commit, "0123456789") != "" {
		return Backend{}, false
	}
	t, err := strconv.ParseInt(commit, 10, 64)
	return Backend{Tag: tag, CommitTime: t}, err == nil
}

// Verdict says whether a deploy may go on.
type Verdict struct {
	Allowed bool
	// Warnings are for a deploy that may go on.
	Warnings []string
	// Refusal says what is not served, by which schema and why, and what to
	// do.
	Refusal string
}

// Serves judges a deploy of target to an environment whose database holds
// the record stored, nil when it has none, while running serves the site, nil
// when no backend does.
//
// The migrations only ever go forward, so the schema the deploy leaves is
// that of the newer, by commit time, of the target and the stored record. It
// must serve the running backend, which stays until it is replaced, and the
// target, which after a rollback is older than the schema.
func Serves(environment string, running *Backend, target Record, stored *Record) Verdict {
	left, ofTarget := target, true
	if stored != nil && stored.CommitTime > target.CommitTime {
		left, ofTarget = *stored, false
	}

	var unserved []string
	if running != nil && running.CommitTime < left.BoundaryTime {
		unserved = append(unserved, fmt.Sprintf("the backend running now, %s (%s),", running.Tag, at(running.CommitTime)))
	}
	if target.CommitTime < left.BoundaryTime {
		unserved = append(unserved, fmt.Sprintf("the version to deploy, %s (%s),", target.Tag, at(target.CommitTime)))
	}
	if len(unserved) > 0 {
		why, remedy := explain(environment, left, ofTarget)
		whose := left.Tag + ", the version to deploy"
		if !ofTarget {
			whose = left.Tag + ", the newest migrated into this database"
		}
		reach := fmt.Sprintf("versions back to %s (%s)", left.BoundaryName, at(left.BoundaryTime))
		if left.BoundaryName == "none" {
			reach = fmt.Sprintf("no earlier version (boundary none, %s)", at(left.BoundaryTime))
		}
		return Verdict{Refusal: fmt.Sprintf("%s cannot run on the schema of %s, which serves %s; reason %s: %s. %s",
			strings.Join(unserved, " and "), whose, reach, left.Reason, why, remedy)}
	}

	v := Verdict{Allowed: true}
	if left.TagsAsHeld {
		v.Warnings = append(v.Warnings, asHeld(left.Tag))
	}
	if !ofTarget && target.TagsAsHeld {
		v.Warnings = append(v.Warnings, asHeld(target.Tag))
	}
	return v
}

func asHeld(tag string) string {
	return "the record of " + tag + " was made from the tags its checkout held (--tags-as-held), so it may miss a version the schema does not serve"
}

// explain says why the schema left serves no more, and what to do about it.
func explain(environment string, left Record, ofTarget bool) (why, remedy string) {
	if left.Reason == FirstMigration {
		why = "the next older version has another first migration"
		if environment == "local" {
			return why, "Reset local staging, which loses its data: scripts/staging reset"
		}
		return why, `Start again with a new database: docs/operator-guide.md, "Start again with a new database"`
	}
	why = "no older version was compared"
	if left.Reason == Removal {
		why = "the next older version reads what the schema has removed"
	}
	// Only a target too far ahead is reached by a step between. One too far
	// behind the database stays there whatever is deployed first.
	none := left.BoundaryName == "none"
	switch {
	case !ofTarget && none:
		return why, fmt.Sprintf("Deploy a version from %s onwards instead", left.Tag)
	case !ofTarget:
		return why, fmt.Sprintf("Deploy a version from %s onwards instead", left.BoundaryName)
	case none:
		return why, fmt.Sprintf("No version can be deployed first: release one that keeps what %s removed and no longer reads it, deploy that, then this", left.Tag)
	default:
		return why, fmt.Sprintf("Deploy a version from %s onwards first, which %s serves", left.BoundaryName, left.Tag)
	}
}

func at(seconds int64) string { return time.Unix(seconds, 0).UTC().Format("2006-01-02T15:04:05Z") }
