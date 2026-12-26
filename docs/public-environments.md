# Public environments

What a public environment adds to the stack every environment runs
(`docs/deployment.md`): its settings, its versions and the deployer that
brings them, polling, publishing and rolling back. What to type is in
`docs/operator-guide.md`.

## Where each setting comes from

A public environment takes every setting from one of four places. The
first two are kept on the host and set by whoever runs the site; the other
two come with the version deployed.

| Source | What it holds | How it changes | The site meanwhile |
|---|---|---|---|
| The values: the swarm's config `nommie-<environment>_values` | The `SITE_` variables of `deploy/public.env.example`: the site's name and DNS record, the Google client's id, the admin, the allowlist, and how the environment is deployed | `values set`, then a deploy, which applies them ([The values](#the-values)) | Stays up, but for a change of the name (below) |
| The secrets: `nommie-<environment>_<name>` | The four credentials ([Secrets](deployment.md#secrets)) | The stacks taken down, the secret made again, a deploy | Down, about a minute |
| The repository, at the version deployed | Everything alike in every environment, written in the stack files and `deploy/Caddyfile`: the database's address and roles, the backend's port and trusted proxies, Google's issuer, Caddy's routes | A new version | As in any deploy |
| The deploy itself | The image tags and the registry, the stack's name, the poller's replicas from `SITE_DEPLOYS`, and the labels `status` reads, listed at the head of `deploy/stack.yaml` | Nothing: they follow from the version and the environment named | — |

A changed value replaces only the services that read it:

- The allowlist, the admin and the client's id reach the backends alone,
  which are replaced one at a time, a new one healthy before an old one
  stops. Open games reconnect at once.
- `SITE_DEPLOYS`, `SITE_ACCEPTS` and `SITE_POLL_INTERVAL` reach the poller alone.
- The name reaches Caddy, whose update stops the old task before it starts
  the new one, since the two cannot hold the host's ports at once: the site
  is down for a few seconds.
- `SITE_DNS_RECORD` and `SITE_DNS_ZONE` reach no service:
  the deploy writes them into Caddy's files, which Caddy reloads without
  dropping a connection ([Caddy's image](deployment.md#caddys-image)).
  `status` shows them as stored, with no arrow.

The stack files are filled in by the Docker command that deploys them, from
its own environment; it cannot read the swarm's config. So a plain
`docker stack deploy` of them is refused for a missing variable: the
deployer, or `deploy/scripts/deploy` in a checkout, fills in the values and
the last group, and runs the migration and the publish step around the main
stack (`docs/deployment.md`, "A deploy").

`status` shows the settings in one place, beside what runs: each stored
value, as `<in effect> -> <stored>` when the next deploy changes it (the
allowlist as a count, with the entries added and removed), whether each
secret exists, and the registry and the number of backends the deploy
worked out. `values show` prints the stored values whole.

## The values

The values are `SITE_` variables, listed with made-up values in
`deploy/public.env.example`. They are not committed, since the repository
is public and they hold the site's name and personal emails. They are
stored as the swarm's config `nommie-<environment>_values`, so that every
way of deploying reads the one copy; they show nothing new, since the same
values are in the backend service's settings. `deploy/<environment>.env` is
ignored by git, for a copy being edited.

`deploy/scripts/values set` refuses a faulty file, naming every fault and
keeping what was stored; its header lists the rules. The allowlist must be
written even when empty, since empty lets anyone sign up. A value is taken
literally and nothing in it is ever run.

A deploy to a public environment reads only the stored values: it unsets
every `SITE_` variable first, and is refused when none are stored or one is
faulty. The stack files read nothing else from the environment that
development sets, so `.env` never reaches a stack.

## Versions and the deployer

A version is the name of a git tag on a commit of `main`: `vYYYY.M.N`, the
Nth release of a month, such as `v2027.3.1`, or `vYYYY.M.N-rc.N`, a
candidate for one. It is written nowhere else but in the label a deploy
records (below). Pushing the tag adds the version to the commit's published
images (below).

The deployer is the image `nommie-deployer` of a commit: its `deploy/`
folder, run once and exiting. It deploys the images of the tag it was built
with, whatever name it was started under, so its scripts, the stack files
and the images always belong to one commit. For a public environment it
first brings them to the host with `deploy/scripts/pull-images`; for `local`,
or a deployer built from uncommitted work, it pulls nothing. A version
tagged before the deployer existed, up to `v2026.12.6`, has none, and cannot be
deployed.

Each deploy, once its backends have converged, names the deployer image
of its commit `nommie-deployer:<environment>` on the host, and records in
the config `nommie-<environment>_deployed` the version, the tag and the
time. The deployer of what an environment runs is then started by that
name, with no version to hand, and `status` shows the record on `last
deployed:`. The name is the host's alone, never pushed, so a tag in the
registry is still written once. Both outlive `down`, which removes stacks
and nothing else, so `up` brings back what was taken down. A deployer
started under that name reads its version from the record, when the record
names its own commit, and is `none` otherwise. `docker image prune -a`
can remove the name even while the poller runs, since the poller's container
is made from the image's name in the registry; the deployer is then started
by a version's name, and the next deploy names it again. The host's weekly
job keeps the name (`docs/deployment-host.md`, "Delete old images each
week").

`up <environment> <version>` hands over: a deployer deploys only its own
commit, so it pulls that version's deployer (for `local` it must be on the
host) and runs `up <environment>` in a container of it,
`nommie-<environment>-up`, attached. It passes on `--images-on-host`,
`BACKEND_REPLICAS`, `DEPLOY_STARTED_BY` and the registry's credentials, a
`TERM` or `INT`, and the exit code. That deployer takes the lock.

`down <environment>` (`deploy/scripts/down`) holds the lock while it removes
the job stacks and the main stack, then waits up to 60 seconds for the
site's networks to go, so that the next deploy starts clean. Volumes,
secrets, values, the record, images, monitoring and the network shared with
Grafana are kept. Starting again is always a deploy: the images are on the
host already, and the migration changes nothing in a current schema.

Run with `DOCKER_HOST=ssh://<host>`, the deployer's container runs on that
host's Docker, and the socket named in `-v` is the host's own, since Docker
resolves a mounted path on the machine that runs the container.

## The hold

Every deploy records on the backend service, in the label
`nommie.started-by`, who started it: `manual`, a person, unless
`DEPLOY_STARTED_BY=automatic` was set; any other value is refused. A deploy
by a person holds the environment at that version, and the poller deploys
nothing while it is held. `resume` sets the label to `automatic` and
restarts nothing; the next deploy by a person sets it back.

A deploy by a person whose update of the main stack fails holds too. A
rollback restores the whole definition from before, the label included, so
the deploy sets the label to `manual` again, once the backend has settled,
since setting a label is an update to Swarm; a paused backend carries this
deploy's `manual` already. When the backend's update or
rollback has not ended, or its rollback stopped paused, the deploy leaves
it alone and says the environment may not be held: `status` shows whether
it is. An automatic deploy that fails leaves the label as Swarm left it.

A deploy also records, in the label `nommie.version`, the version it was
started as, which `status` prints. The deployer takes it from the name its
own container was started under: a version's tag, `none` for a commit, or
under `nommie-deployer:<environment>` the version recorded (above).
It finds that container by the host name Docker gives it, so it is never
started with `--hostname` or `--network host`.
One commit may carry several versions, so a release tagged on the commit of
a candidate that runs leaves `version:` at the candidate, and the poller,
which compares commits, deploys nothing for it. Like the hold, the label
belongs to the service: a deploy that changes only the label replaces no
backend, and a rollback restores it with the image. A service deployed from
a commit that predates the label shows `unknown`.

## Polling

The poller is the main stack's service `poller`, a container of the
deployed version's deployer image running `deploy/scripts/poll`, so every
deploy replaces it. Every `SITE_POLL_INTERVAL` seconds it lists the backend image's tags in the
registry and, when nothing holds the environment and the lock is free,
goes through the versions the environment accepts from the highest down, as
far as the version running and the one it last started. The first whose
deploy the schema can serve (`docs/schema.md`, "What a deploy refuses") is
the one it deploys, so an environment that lags behind takes the step
between by itself. A version it passes over is considered again at the next
look; when none may be deployed the environment waits for a person, and the
poller's log says why. A version built from the commit the backend runs ends
the search. It starts the chosen version's deployer as a container of its own, `nommie-<environment>-automatic-deploy`, which
deploys exactly as one started by hand, with `DEPLOY_STARTED_BY=automatic`
and the number of backends the service has. The deploy goes on in that
container while it replaces the poller.

Three stored values set it, with no default:

| Value | What it takes |
|---|---|
| `SITE_DEPLOYS` | `poll`: the poller runs; `manual`: it has no replica |
| `SITE_ACCEPTS` | `candidates`: every version; `releases`: full versions alone |
| `SITE_POLL_INTERVAL` | seconds between looks, a whole number above 0, and so the longest wait between a version's tag and its deploy starting |

Local staging never polls: its poller has no replica, `0/0` in
`docker service ls`. A version that predates the poller has none, and its
deploy removes the poller's service; polling starts again with the next
deploy by hand of a version that has one.

Before it starts a version, the poller records it in the config
`nommie-<environment>_automatic-deploy`, and it never starts a recorded
version again, nor any below it, so one whose deploy fails is not retried:
a newer version, or a deploy by a person, follows. A container that Docker fails to start
never ran, so its record is removed and the next look tries again. After a
deploy by hand of an older version and `resume`, the site stays there
until a newer version is tagged.

Nothing sends a message when an automatic deploy fails. The admin page's
Deploys tab, `status` and the poller's log say what happened, and the deploy's container is kept, for its
exit code and log, until the next automatic deploy. The poller logs a line
only when what it finds changes.

## Publishing

CI publishes a commit's images to GitHub's container registry (GHCR) only
once every job of its push to `main` has passed: the `publish` job pushes
the images `staging-build` built and `staging-deploy` and
`staging-browser` tested, and builds nothing. The three jobs that load
the images, `publish` and the two that test, do so only when the file
matches the SHA-256 `staging-build` gave for it.
Caddy's image is the one already published for its Dockerfile, when it can be
pulled, and is built otherwise. A published image is therefore the proof
that CI passed, and is the only one a deploy asks for. A merge is no
evidence: work merges before `release-test`, which deploys versions on local staging, and `release-publishing` have run. A commit
that changed documents alone has no images. GHCR now and then fails a push
with "unknown blob", a fault of its own: run the `publish` job again, which
pushes only what is missing.

A tag in the registry is written once: `scripts/publish-images` and
`scripts/publish-version` leave a tag that is there, and push nothing
unless the registry answers that a tag is absent. The backend is written
last, so that its tag means the others are there. Asking and pushing are
not one step: two runs on `main` that both rebuilt Caddy after a change to
its Dockerfile can both find its tag absent, and the second push replaces
the first. Both images passed CI; a version already tagged on the first
then fails in the release workflow with "names another digest". Pushing a
version's tag runs `.github/workflows/release.yml`, which adds the version
as a tag to all four images; a version pushed before its commit's images
are published fails there, and the job is run again by hand.

The package `nommie-deployer` is set public by hand once, as the others
were; until then a deploy is refused as denied.

`deploy/scripts/pull-images` asks about all four images first, and refuses when
any is absent or denied, which usually means a package is still private. When
the registry cannot be reached, or Docker fails to pull an image it has, it
goes on with the image on the host and says so. A version whose commit
predates published images is refused. The packages are public, so a deploy
needs no credentials; `REGISTRY_USER` and `REGISTRY_PASSWORD`, when set, are
passed to the registry for its token.

## Rolling back

A rollback is a new version tagged on an earlier commit, deployed by its
own deployer, which runs the older commit's scripts. The database is not
rolled back: the earlier backends run on the schema as it is. One version
back is always safe, since a removal waits one release. Further back, the
deploy is refused when something the earlier version reads was removed since
(`docs/schema.md`, "What a deploy refuses"); `status` says on `schema:` how
far back the schema serves.

If the backends' update then fails, Swarm restores the newer backends and
the older front end stays published, which the deploy says. A newer backend
serves the older page, unless it raised its compatibility number since,
when the page asks to reload and gets itself again until the next deploy.

## Images built elsewhere

When the registry cannot serve the images, they are built from a clean
checkout under the published names, loaded onto the host and deployed with
that commit's deployer given `--images-on-host`. It pulls nothing and asks
the registry about no image, says so in the log, and refuses the deploy
naming each image missing from the host. Only the deploy's report asks the
registry, for the highest version, which reads `unknown` when it cannot
answer. Without the flag an answer of absent refuses a deploy, so that an
untested commit cannot pass for a published one unnoticed; an automatic
deploy can never pass it. A clean build has the name the published image
would have, so the next pull replaces it. In an emergency, `--allow-dirty`
beside `--public` builds a checkout with local changes, and
`deploy/scripts/deploy` takes any tag. The build lists origin's version tags
to find which versions its schema serves. When origin cannot be reached,
`--tags-as-held` makes it go by the tags the checkout holds, and the deploy
warns that a version may have been missed.
