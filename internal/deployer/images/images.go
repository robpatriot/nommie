// Package images names the images of a commit and brings them to the host.
//
// CI publishes a commit's images only once every job of its run on main has
// passed, so an image in the registry is the proof that CI passed.
package images

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/robpatriot/nommie/internal/deployer/registry"
)

// Set is the images of one commit.
type Set struct {
	// Prefix begins the names, ending in a slash: the registry's for a public
	// environment, and nothing for local staging, so that a local build never
	// passes for a published image.
	Prefix string
	// Tag is the commit's, and CaddyTag that of Caddy's image (CaddyTag).
	Tag, CaddyTag string
}

// CaddyTag is the tag of Caddy's image, a hash of its Dockerfile, as
// scripts/build-images gives it: so a deploy replaces Caddy, which drops every
// connection, only when Caddy itself changed.
func CaddyTag(dockerfile []byte) string {
	sum := sha256.Sum256(dockerfile)
	return hex.EncodeToString(sum[:])[:12]
}

// Caddy, Frontend, Deployer and Backend name the images.
func (s Set) Caddy() string    { return s.Prefix + "nommie-caddy:" + s.CaddyTag }
func (s Set) Frontend() string { return s.Prefix + "nommie-frontend:" + s.Tag }
func (s Set) Deployer() string { return s.Prefix + "nommie-deployer:" + s.Tag }
func (s Set) Backend() string  { return s.Prefix + "nommie-backend:" + s.Tag }

// FakeIDP is the fake identity provider's, which local staging alone runs.
func (s Set) FakeIDP() string { return s.Prefix + "nommie-fakeidp:" + s.Tag }

// Published are the images that the registry holds of a commit, the backend's
// last, as they are published.
func (s Set) Published() []string {
	return []string{s.Caddy(), s.Frontend(), s.Deployer(), s.Backend()}
}

// Host is what is asked of Docker. *docker.Client is one.
type Host interface {
	Pull(ctx context.Context, image string) error
	HasImage(ctx context.Context, image string) (bool, error)
}

// Bring brings the published images to the host. The registry is asked about
// all of them first, and an answer that one is absent or denied is always
// obeyed: nothing is pulled. When the registry cannot say, or Docker fails to
// pull an image it has, the one already on the host is used, and log says so.
func (s Set) Bring(ctx context.Context, host Host, credentials registry.Credentials, log func(format string, args ...any)) error {
	present := map[string]bool{}
	var refusals []error
	for _, name := range s.Published() {
		image, tag, ok := registry.ParseReference(name)
		if !ok {
			return fmt.Errorf("%s is not the name of an image in a registry", name)
		}
		switch registry.Ask(ctx, image, tag, credentials).State {
		case registry.Present:
			present[name] = true
		case registry.Absent:
			refusals = append(refusals, fmt.Errorf("the registry has no %s: CI has not finished, a job failed, or the commit changed documents alone", name))
		case registry.Denied:
			refusals = append(refusals, fmt.Errorf("the registry refused to say whether it has %s: the package may still be private", name))
		case registry.Unknown:
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
	}
	if len(refusals) > 0 {
		return errors.Join(refusals...)
	}

	var missing []string
	for _, name := range s.Published() {
		if present[name] {
			log("pulling %s", name)
			err := host.Pull(ctx, name)
			if err == nil {
				continue
			}
			if ctx.Err() != nil {
				return err
			}
			log("%v: going on with the %s on the host", err, name)
		} else {
			log("the registry could not be asked about %s: going on with the image on the host", name)
		}
		has, err := host.HasImage(ctx, name)
		if err != nil {
			return err
		}
		if !has {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("not on the host, and not pulled: %s", strings.Join(missing, " "))
	}
	return nil
}
