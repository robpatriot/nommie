package deploy

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/values"
)

// Caddy's volume, at /etc/caddy, holds each set of its files in a folder named
// after a hash of the contents, and current, the name of the set last loaded,
// from which a Caddy that starts reads. A set is copied under a temporary name
// and renamed once complete, so a folder of that name is always whole and a set
// already there is not copied again. current moves only once Caddy has loaded the
// set, so a Caddy that starts never reads one that was refused. The files are
// written as root, and Caddy, which runs as another user, can only read them.

const readCurrent = `cat /etc/caddy/current 2>/dev/null || true`

const copySet = `
set -e
rm -rf "/etc/caddy/.$1.tmp"
# A set already there is whole; its copy is read and dropped, so that the
# sender is not cut off.
if [ -d "/etc/caddy/$1" ]; then cat >/dev/null; exit 0; fi
mkdir "/etc/caddy/.$1.tmp"
tar -x -C "/etc/caddy/.$1.tmp"
chown -R 0:0 "/etc/caddy/.$1.tmp"
chmod -R a+rX,go-w "/etc/caddy/.$1.tmp"
mv "/etc/caddy/.$1.tmp" "/etc/caddy/$1"`

// current is replaced by a rename, so a Caddy that starts meanwhile reads
// either name whole; then every other set goes.
const pointCurrent = `
set -e
cd /etc/caddy
echo "$1" > .current.tmp
mv .current.tmp current
for entry in * .[!.]* ..?*; do
  [ -e "$entry" ] || continue
  [ "$entry" = current ] || [ "$entry" = "$1" ] || rm -rf "$entry"
done`

type file struct {
	name string
	body []byte
}

// caddySet is the Caddyfile and the files it imports, and the set's name.
//
// The dynamic DNS import is the block with the stored zone and the label taken
// from SITE_HOST written in, where SITE_DNS_RECORD is dynamic, and a comment
// alone otherwise and on local staging. They are in the files and not in Caddy's
// environment, so that a Caddy started on the set before never meets values that
// set cannot read, and a change of them is a reload.
func caddySet(files fs.FS, variant string, stored map[string]string) (set []file, name string, err error) {
	dynamic := stored["SITE_DNS_RECORD"] == "dynamic"
	dns := "dynamic-dns.manual"
	if dynamic {
		dns = "dynamic-dns.dynamic"
	}
	list := sha256.New()
	for _, f := range []struct{ name, source string }{
		{"Caddyfile", "Caddyfile"}, {"dynamic-dns", dns}, {"hsts", "hsts." + variant},
	} {
		body, err := fs.ReadFile(files, f.source)
		if err != nil {
			return nil, "", err
		}
		if f.name == "dynamic-dns" && dynamic {
			zone := stored["SITE_DNS_ZONE"]
			label, ok := values.DNSLabel(stored["SITE_HOST"], zone)
			if !ok {
				return nil, "", errors.New("SITE_HOST is not in SITE_DNS_ZONE")
			}
			body = bytes.ReplaceAll(body, []byte("ZONE LABEL"), []byte(zone+" "+label))
		}
		set = append(set, file{f.name, body})
		// Over each file's name and hash, so that no two sets share a name.
		sum := sha256.Sum256(body)
		_, _ = fmt.Fprintf(list, "%s  %s\n", hex.EncodeToString(sum[:]), f.name)
	}
	return set, hex.EncodeToString(list.Sum(nil))[:12], nil
}

func archive(set []file) (string, error) {
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for _, f := range set {
		header := &tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.body)), Typeflag: tar.TypeReg}
		if err := w.WriteHeader(header); err != nil {
			return "", err
		}
		if _, err := w.Write(f.body); err != nil {
			return "", err
		}
	}
	err := w.Close()
	return out.String(), err
}

// reloadCaddy hands Caddy this deploy's files and has the running Caddy reload
// them, which drops no connection. The update of the main stack has succeeded by
// then and set the label of whoever started the deploy, and nothing rolls it
// back, so a deploy by a person that fails here stays held.
func (d *Deploy) reloadCaddy(ctx context.Context) error {
	err := d.loadSet(ctx)
	if err == nil || ctx.Err() != nil {
		return err
	}
	d.log("%v", err)
	if d.StartedBy == environment.Manual {
		d.held()
	}
	return errSaid
}

func (d *Deploy) loadSet(ctx context.Context) error {
	set, name, err := caddySet(d.Files, d.variant(), d.stored)
	if err != nil {
		return fmt.Errorf("the files for Caddy cannot be made: %w", err)
	}
	service := d.env.Stack() + "_caddy"
	// The container is on the daemon's host, as every task is on local staging
	// and on a public environment's single node.
	ids, err := d.docker.RunningContainers(ctx, service)
	if err != nil {
		return err
	}
	if len(ids) != 1 {
		return fmt.Errorf("%s has not exactly one running container on the daemon's host (%s): its files cannot be reloaded",
			service, strings.Join(ids, " "))
	}
	id := ids[0]
	asked, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	current, err := d.docker.Exec(asked, id, "", "sh", "-c", readCurrent)
	if err != nil {
		return fmt.Errorf("%s's volume cannot be read: its files were not reloaded: %w", service, err)
	}
	current = strings.TrimSpace(current)

	if name != current {
		body, err := archive(set)
		if err != nil {
			return err
		}
		if err := d.changeVolume(ctx, id, body, "sh", "-c", copySet, "sh", name); err != nil {
			return fmt.Errorf("the files cannot be copied into %s's volume: they were not reloaded: %w", service, err)
		}
	}

	d.log("reloading %s with the set %s", service, name)
	if err := d.reload(ctx, id, name); err != nil {
		// What does not say that Caddy refused may be a reload that goes on in
		// the container and may yet load the set. So the set stays; current,
		// unmoved, still names one that loads.
		if refused := (*docker.Error)(nil); !errors.As(err, &refused) {
			return fmt.Errorf("%s did not answer the reload: which set it serves is not known: %w", service, err)
		}
		if name != current {
			_ = d.changeVolume(ctx, id, "", "rm", "-rf", "/etc/caddy/"+name)
		}
		return fmt.Errorf("caddy refused the new configuration, and %s serves the one before: %w", service, err)
	}
	if name == current {
		return nil
	}
	if err := d.changeVolume(ctx, id, "", "sh", "-c", pointCurrent, "sh", name); err != nil {
		return fmt.Errorf("%s serves the set %s, but current cannot be pointed at it: a Caddy that starts again reads the set before: %w",
			service, name, err)
	}
	return nil
}

// reload has Caddy load a set. Caddy itself skips a configuration that has not
// changed.
func (d *Deploy) reload(ctx context.Context, container, name string) error {
	ctx, cancel, err := untilDone(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	_, err = d.docker.Exec(ctx, container, "", "caddy", "reload", "--adapter", "caddyfile",
		"--address", "localhost:2019", "--config", "/etc/caddy/"+name+"/Caddyfile")
	return err
}

func (d *Deploy) changeVolume(ctx context.Context, container, stdin string, command ...string) error {
	ctx, cancel, err := untilDone(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	_, err = d.docker.ExecAsRoot(ctx, container, stdin, command...)
	return err
}

// untilDone is a context for a change: it is not begun once ctx has ended, and
// once begun only stepLimit ends it.
func untilDone(ctx context.Context) (context.Context, context.CancelFunc, error) {
	if ctx.Err() != nil {
		return nil, nil, context.Cause(ctx)
	}
	ctx, cancel := context.WithTimeoutCause(context.WithoutCancel(ctx), stepLimit, fmt.Errorf("no answer within %s", stepLimit))
	return ctx, cancel, nil
}
