# 65. Caddy takes its Caddyfile from a volume, by reload

Status: accepted, on 2026-12-20; amended on
2026-12-21 and 2026-12-24; amended on
2026-12-31

## Context
The Caddyfile and the files it imports were Swarm configs on the Caddy
service. A config cannot change in place, so every change to one changed
the service's definition and Swarm replaced Caddy: the site dropped every
connection while Caddy restarted. A Caddyfile that did not load left Caddy
to Swarm's rollback, which, with Caddy's ports in host mode, can wait a
fixed minute for a task it never places, with the site down.

Caddy can load a new configuration while it runs (`caddy reload`): it keeps
every connection, and refuses one that does not load and goes on serving
the old. A Caddy that starts for any reason, a crash or a node's restart,
must still read a configuration that loads.

## Decision
- The Caddy service mounts a named volume, `caddy-config`, at
  `/etc/caddy`. None of the files is a Swarm config. Once the main stack
  has converged, the deploy copies them into the volume through
  Caddy's running container (`docker exec`) and runs `caddy reload` there.
  Every file in the volume is root's; Caddy only reads them.
- Caddy's admin endpoint is on, at `localhost:2019` in Caddy's own network
  namespace. Only a process in Caddy's container reaches it.
- Each set of files has a folder named after a hash of its contents,
  copied under a temporary name and renamed once whole. `/etc/caddy/current`
  names the set last loaded, and moves, by a rename, only after Caddy has
  accepted the set; every other set is then removed. A refused set is
  removed and the deploy fails, naming Caddy with Caddy's error.
- Caddy's image starts Caddy from the set `current` names, or, with no
  `current`, from an empty configuration with the admin endpoint alone, so
  a first deploy reloads Caddy as any other does.

## Alternatives rejected
- **A job stack that writes the volume, as the publish step does.** An
  extra stack and wait, and the reload still needs `docker exec`.
- **Caddy's `--watch`.** Documented for development only, and it gives the
  deploy no signal that a file did not load.
- **A bind mount of a host folder.** The host would need a folder made and
  owned for it, and the deploy may run on another machine.
- **Caddy's `--resume`.** The saved configuration has the environment's
  values, such as the site's address, written into it, so a Caddy replaced
  for a new address would start on the old one; and it needs a second
  volume.
- **One fixed path overwritten by each deploy.** A refused file would stay
  there, and the next Caddy to start would read it.
- **Reloading before the main stack's update.** On a first deploy there is
  no Caddy yet, and a Caddyfile that needs a plugin of a new image would be
  refused by the old one.

## Consequences
- A change to the Caddyfile or the files it imports drops no connection; a
  broken one fails the deploy within seconds with the site serving as
  before. Caddy is replaced only when its image or its environment changes.
- A refused Caddyfile leaves the backends on the new version and Caddy on
  the files from before; a deploy by a person stays held.
- The deploy needs Caddy's one running container on the daemon's host, as
  every task is on a single node.
- The first deploy of this rule to an environment replaces Caddy, whose
  image changes, with one on a new, empty volume: the site is down from
  Caddy's stop until the reload, after the main stack has converged.
- Swarm configs of Caddy's files from before this rule stay in the swarm,
  unused, until removed by hand.
