package poller

import (
	"strings"

	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

// floor is the higher of the version running and the one last started
// automatically. A name that is not a version, such as a commit, sets none.
func floor(running, recorded string) (version.Version, bool) {
	set := version.Descending([]string{running, recorded}, version.Candidates)
	if len(set) == 0 {
		return version.Version{}, false
	}
	return set[0], true
}

// considered are the versions that may be deployed next, the highest first,
// of accepted, which is in that order too. They are those above both the
// version running and the one recorded as last started; with neither, every
// version is new, and the highest alone is considered.
func considered(accepted []version.Version, running, recorded string) []version.Version {
	above, set := floor(running, recorded)
	if !set {
		return accepted[:min(1, len(accepted))]
	}
	for i, v := range accepted {
		if version.Compare(v, above) <= 0 {
			return accepted[:i]
		}
	}
	return accepted
}

// Build is what a version's image says of it.
type Build struct {
	Version string
	Record  schema.Record
	// Whole says that the image carries a whole record.
	Whole bool
}

// Verdict says whether a version may be deployed, and if not, why.
type Verdict struct {
	Allowed bool
	Refusal string
}

// judge says whether the schema lets a version be deployed, by the rule a
// deploy itself applies. running is nil when no backend runs, and stored when
// the database holds no record.
func judge(env string, build Build, running *schema.Backend, stored *schema.Record) Verdict {
	if !build.Whole {
		return Verdict{Refusal: "its image carries no record of the versions its schema serves"}
	}
	served := schema.Serves(env, running, build.Record, stored)
	return Verdict{Allowed: served.Allowed, Refusal: served.Refusal}
}

// needs joins the faults a check printed, one a line, and is empty when it
// named none.
func needs(output string) string {
	var faults []string
	for line := range strings.Lines(output) {
		if fault := strings.TrimSpace(line); fault != "" {
			faults = append(faults, fault)
		}
	}
	return strings.Join(faults, "; ")
}

// settled says whether Swarm is done with the backend's last update. Setting
// a label is an update too, which would disturb one that is not.
func settled(state string) bool {
	return state == "" || state == "completed" || state == "rollback_completed"
}
