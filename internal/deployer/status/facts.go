package status

import (
	"context"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/registry"
	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/stack"
	"github.com/robpatriot/nommie/internal/deployer/values"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

// Answer is what was found for a question: Found, with a value, None, or
// Unknown, the zero, when it was not answered.
type Answer[T any] struct {
	State State
	Value T
}

// State says which of the three an answer is.
type State int

const (
	Unknown State = iota
	None
	Found
)

// Is is an answer that was found.
func Is[T any](value T) Answer[T] { return Answer[T]{Found, value} }

func answer[T any](value T, found bool, err error) Answer[T] {
	switch {
	case err != nil:
		return Answer[T]{}
	case !found:
		return Answer[T]{State: None}
	}
	return Is(value)
}

// Facts are what the lines are made from.
type Facts struct {
	Environment string
	// Backend is the definition of the backend service. None is an
	// environment that is not deployed.
	Backend Answer[docker.Service]
	Schema  Answer[schema.Record]
	Poller  Answer[docker.Replicas]
	// MissingSecrets are the secrets the swarm lacks, in the order to show.
	MissingSecrets Answer[[]string]

	LastDeployed, LastAutomatic Answer[environment.Deployed]
	// AutomaticContainer is that of the last automatic deploy.
	AutomaticContainer Answer[docker.Container]

	// What follows is of a public environment alone.

	// Highest is the highest version the environment accepts.
	Highest Answer[string]
	Stored  Answer[map[string]string]
	// Names are the variables of the example, in its order.
	Names []string
	// Settings say where each variable reaches a service.
	Settings map[string]stack.Setting
	// Env holds, for each service that Settings names, its NAME=value
	// settings.
	Env map[string]Answer[[]string]
}

// Source is what the facts are read from, besides Docker.
type Source struct {
	// Secrets are the names of the secrets the environment's stacks use.
	Secrets  []string
	Names    []string
	Settings map[string]stack.Setting

	Image registry.Image
	// Page is how many tags to ask for at once. With 0 the registry is not
	// asked, and what it would have said is unknown.
	Page        int
	Credentials registry.Credentials
	// RegistryLimit is how long the registry is given in all, so that one
	// that does not answer costs its line alone: a deploy's report runs
	// status under a limit of its own.
	RegistryLimit time.Duration
}

// schemaLimit bounds each of the two questions about the schema record, for
// the same reason as Source.RegistryLimit.
const schemaLimit = 5 * time.Second

// Gather asks for the facts. A question that fails leaves its fact Unknown and
// ends no other; report is given the failures of Docker.
func Gather(ctx context.Context, env *environment.Environment, from Source, report func(error)) Facts {
	f := Facts{Environment: env.Name, Names: from.Names, Settings: from.Settings, Env: map[string]Answer[[]string]{}}
	noted := func(err error) error {
		if err != nil {
			report(err)
		}
		return err
	}

	services, listErr := env.Services(ctx)
	replicas, polls := services["poller"]
	f.Poller = answer(replicas, polls, noted(listErr))
	read := func(short string) Answer[docker.Service] {
		if _, found := services[short]; !found {
			return answer(docker.Service{}, false, listErr)
		}
		service, err := env.Service(ctx, short)
		return answer(service, true, noted(err))
	}
	f.Backend = read("backend")
	// The database is asked though the backend's definition cannot be read.
	if _, deployed := services["backend"]; deployed {
		record, found, err := env.SchemaRecord(ctx, schemaLimit)
		f.Schema = answer(record, found, err)
	}

	missing, err := env.MissingSecrets(ctx, from.Secrets)
	f.MissingSecrets = answer(missing, true, noted(err))
	deployed, found, err := env.LastDeployed(ctx)
	f.LastDeployed = answer(deployed, found, noted(err))
	deployed, found, err = env.LastAutomatic(ctx)
	f.LastAutomatic = answer(deployed, found, noted(err))
	if f.LastAutomatic.State == Found {
		container, found, err := env.AutomaticContainer(ctx)
		f.AutomaticContainer = answer(container, found, noted(err))
	}

	if env.Name == environment.Local {
		return f
	}
	text, found, err := env.Values(ctx)
	f.Stored = answer(values.Stored(string(text), from.Names), found, noted(err))
	if f.Stored.State != Found {
		return f
	}
	if accepts := version.Accepts(f.Stored.Value["SITE_ACCEPTS"]); accepts.Valid() {
		f.Highest = highest(ctx, from, accepts)
	}
	for variable, setting := range from.Settings {
		if _, stored := f.Stored.Value[variable]; !stored {
			continue
		}
		if _, asked := f.Env[setting.Service]; asked {
			continue
		}
		service := f.Backend
		if setting.Service != "backend" {
			service = read(setting.Service)
		}
		f.Env[setting.Service] = Answer[[]string]{service.State, service.Value.Env}
	}
	return f
}

func highest(ctx context.Context, from Source, accepts version.Accepts) Answer[string] {
	if from.Page == 0 {
		return Answer[string]{}
	}
	ctx, cancel := context.WithTimeout(ctx, from.RegistryLimit)
	defer cancel()
	tags, err := registry.Tags(ctx, from.Image, from.Page, from.Credentials)
	if err != nil {
		return Answer[string]{}
	}
	versions := version.Descending(tags, accepts)
	if len(versions) == 0 {
		return Answer[string]{State: None}
	}
	return Is(versions[0].String())
}

// effect is the value of a variable that the running services hold: None
// when no service holds it.
func (f Facts) effect(variable string) (value Answer[string], unset bool) {
	if variable == "SITE_BACKENDS" {
		// No setting holds this one: it is how many backends the service
		// wants.
		return f.backends(), false
	}
	setting, passed := f.Settings[variable]
	if !passed {
		return Answer[string]{State: None}, false
	}
	env := f.Env[setting.Service]
	if env.State != Found {
		return Answer[string]{State: env.State}, false
	}
	unset = true
	for _, entry := range env.Value {
		if held, ok := strings.CutPrefix(entry, setting.Name+"="); ok {
			value, unset = Is(setting.Value(held)), false
		}
	}
	return value, unset
}
