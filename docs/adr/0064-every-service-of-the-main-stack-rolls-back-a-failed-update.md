# 64. Every service of the main stack rolls back a failed update

Status: accepted, on 2026-12-20; amended on 2026-12-20; amended on 2026-12-21; amended on 2026-12-31

## Context
When an update of a service fails, Swarm by default pauses it. A paused
update leaves the old tasks serving, but the service's definition names
the new image: a task that crashes or restarts afterwards comes back on
the broken version, and on an environment with one backend one crash takes
the site down. Caddy publishes its ports in host mode, so its update stops
the old task before it starts the new one: a failed Caddy update with
pause leaves no Caddy at all until the next deploy. Who started a deploy
is a label on the backend service's definition, so anything that restores
the definition restores the label too.

## Decision
- Every service of the main stack, on every environment, has
  `update_config.failure_action: rollback`: Swarm restores the definition
  the service had before the deploy by itself. `scripts/check-environments`
  fails when a service lacks it.
- The backends' rollback has `parallelism: 1` and `order: start-first`, as
  their update has, so that a backend is always serving. The other
  services keep Swarm's default order, stop-first, which Caddy needs for
  its ports. A rollback that itself fails pauses, Swarm's default.
- The deploy waits for a rollback to end, up to 120 seconds from
  when it first sees one, holding the lock, then fails naming each service
  rolled back. An update or a rollback that stops paused fails the deploy
  as soon as no other service is rolling back.
- A rollback-order deploy, which publishes the older front end before the
  backends, leaves that front end published when the backends roll back,
  and says so.

## Alternatives rejected
- **Pause, Swarm's default.** The trap above, and a person needed for
  every failure.
- **Rollback for the backends alone.** One exception to explain, and Caddy
  is the service that gains the most.
- **Failing the deploy at the first sight of a rollback.** It would free
  the lock while Swarm still restores the service, and a second deploy
  could start on a half-restored one.
- **Publishing the newer front end again after a failed rollback-order
  deploy.** It needs that commit's images on the host and a second publish
  path in the deploy, for a case that needs both a failed rollback deploy
  and a change of the compatibility number between the two versions.

## Consequences
- A failed update leaves each service as it was before the deploy, and
  nothing on the service names the broken version.
- A failed deploy holds the lock while Swarm rolls back, usually about ten
  seconds longer. A rollback of Caddy, which follows only a change of its
  image or environment since a new Caddyfile is reloaded (record 65), can
  take a minute more, with the site down: Caddy stops before its replacement starts, and its port is in host
  mode, so a task its restart policy makes on the broken definition is
  never placed, and Swarm's rollback waits its fixed one-minute timeout for
  that task to stop. Whether the task appears depends on timing.
- After a failed rollback-order deploy, newer backends may serve an older
  page; a page whose compatibility number the backends no longer accept
  asks to reload, and gets itself again, until the next deploy.
- The rollback restores the label `nommie.started-by` of the deploy
  before; record 50 says how a deploy by a person keeps the hold.
