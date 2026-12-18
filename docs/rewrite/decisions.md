# Nommie rewrite — decisions

The design decisions for rewriting Nommie in Go, grouped by area. Each decision states what to do and why.

- **This document is the authority on what to build.** Keep it true: a change that contradicts a decision updates the decision in the same change.
- `open-items.md` lists what is still undecided.
- `v2-reference/` describes the Rust version, `nommie-v2`, kept in a separate repository checked out beside this one. It is background, not instruction; where it differs from a decision, the decision wins.
- This document and `v2-reference/` are temporary. Once the rewrite has fully superseded v2, sort this document's content, then delete both:
  - a choice that is costly to reverse, and whose reason the code cannot show, goes to a record in `docs/adr/`, with that reason and the alternatives rejected;
  - how the system behaves goes to the topic documents under `docs/`;
  - the build order, status notes and comparisons with v2 are deleted.
- Until then, do not renumber decisions, and move one out only as a task agreed for that purpose, which moves the citations with it: other documents cite them by number.

**Contents**

- **Scope:** D-01 to D-02
- **Architecture:** D-06 to D-09
- **Storage and transactions:** D-16
- **API and connections:** D-20
- **Game lifecycle and the lobby:** D-23 to D-29
- **Testing:** D-41
- **Process and operations:** D-44 to D-51

---

## Goals and constraints

- **Write the backend in Go**, to a high standard: idiomatic code that makes good use of the language. Improving Go skill is itself a goal of the project.
- **Use one backend language.** Port everything, including the AI players and the simulator.
- **Port by understanding, not by translating.** Read v2, understand it, then implement the good parts again from scratch. This applies everywhere and especially to error handling, which v2 implemented several times in conflicting ways.
- **Rewrite the frontend from scratch if that is cleaner**, but preserve its design and its responsiveness (good behaviour on low-resolution screens and during resizing). That work must not be lost.
- **Support Postgres only.** No other database and no in-memory database. Remove every trace of v2's multi-database handling.
- **Preserve these v2 capabilities:** request tracing with an identifier shown to a user who hits an error; UI responsiveness; internationalisation.
- **Do not migrate v2 data.** The rewrite starts with an empty database. v2 is removed entirely once the rewrite is live: nothing of it keeps running and nothing is brought across.
- **Prefer simulated clocks in tests**, for speed and repeatability. Do not use short real timeouts to make tests fast.
- **Treat scalability as a learning goal.** Expected use is friends and family for an extended period, but the system must be designed so that it can scale out.
- **Treat automatic deployment and updates without downtime as learning goals too.** Both are more than a game for friends and family needs. They are built for the understanding they give, in stages, on public staging first (D-47, D-51).
- Everything remains open to discussion, including the capabilities listed above.

---

## Scope

### D-01 — Feature scope for the first version

**Keep as in v2**

- Lobby: create a game with a name, list joinable games, list the user's own games; join, leave, rejoin; ready-up, after which the host starts the game; the host can delete a game.
- Spectating. Any signed-in user may watch any game, since all games are public (D-02).
- The host adds and removes AI seats. A human who leaves mid-game is replaced by an AI and may rejoin.
- The full 26-round game with the current rules; score table and round history; last-trick display.
- Settings: theme (standard, high roller and oldtime, all offered), colour scheme, language, card-play confirmation, trick display pause.
- Five languages. The guide page.
- Admin page: search users, grant and revoke admin, audit log.
- Rate limiting and redaction of personal data from logs, with simpler implementations.
- The AI simulator, as a developer tool for choosing and tuning the AI players.

**Reduce**

- **AI players: Reckoner, the strong player, and three players ported from v2**: Strategic (named Strategist here), Tactician and Heuristic, all offered to hosts in new games. There is no limit on how many AI players there are, nor on how they play or how strong they are. Decided on 2026-12-14. Improve them further later, using the simulator.
- **AI difficulty: three fixed levels per AI seat** — strong, medium and weak — chosen independently of personality. Until the medium and weak levels are built, Reckoner, Strategist, Tactician and Heuristic are offered at strong only. Strong is the default and gives the AI perfect memory of the cards played; medium and weak degrade its memory. A host who changes nothing gets the personality at its best.
- **AI configuration:** drop the free-form per-game configuration overrides and the 0–100 memory level. Personality and difficulty are the only choices.
- **The AI package owns what a personality and a difficulty mean, and which exist.** The engine stores both for a seat as labels it never interprets; the server checks a host's choice against the AI package before it reaches the engine. A stored game may carry a label that has since been renamed or dropped, so the AI package must have a rule for a label it does not recognise: a game does not start while a seat holds a player that is not offered, and in a started game the default player plays such a seat.
- **Backend-status banner:** replace the healthy / suspect / degraded machinery with a simple "reconnecting…" indicator driven by the stream.

**Add**

- **Admins may delete any game** (D-24).
- **Close games that have only AI players.** When the last human explicitly leaves a game, end it. Closing the browser is not leaving. Full all-AI games remain possible in the engine and simulator, which have no server or database; server-level tests use a scripted player in a human seat.

**Play patterns to support**

Games are often played in one sitting of 30–60 minutes, and sometimes paused and resumed later. Support both: a game in progress with human players never expires because of inactivity.

**Defer**

- Stats and leaderboards (the bids and plays tables retain the data).
- "It's your turn" notifications by email or push.
- Installing to a phone home screen.
- Private games (D-02).

**Not planned:** in-game chat, sound.

**Clean-up of unstarted games:** a game not yet started is deleted when its last human leaves (D-24). Otherwise, do not remove idle unstarted games automatically. The host or an admin deletes them by hand. Add automatic removal later only if it proves necessary.

### D-02 — Private games: out of scope for now

Leave private games out of the first version. They may be added in a later update. All games are visible to every signed-in user, as in v2.

Who may view a game is decided in D-25; revisit it when private games are added.

---

## Architecture

### D-06 — Caddy as the single front door

Use Caddy to terminate HTTPS, serve the static frontend files and forward `/api` to Go. Do **not** serve static files from Go. The choice of proxy may be revisited if a reason appears.

**Why Caddy serves the files:** each frontend build gives its files new names. During a rolling restart an old backend would not have the files the new page asks for. Caddy serves them from one place that holds the current build and the builds before it (D-47), so a page finds its files whichever backend answers its calls. The page also still loads while no backend is up, so the app can show "reconnecting". Compression, caching headers and the fallback to the app page are Caddy configuration, not Go code.

**A custom Caddy image, with two plugins**

- Production runs on a home connection with a changing address, and certificates come from Let's Encrypt by the Cloudflare DNS challenge. Keep v2's custom image with the Cloudflare DNS plugin.
- Add the dynamic DNS plugin (`caddy-dynamicdns`) to the same image, so Caddy also keeps the DNS record pointed at the current address. This replaces the separate updater process on the host. The record is DNS-only, not proxied.
- Retire the old updater only after the plugin has been seen to update the record. If the plugin proves unreliable, keep the updater.
- The image carries no frontend files. Caddy serves them from a volume that a deploy fills (D-47), so a frontend change does not replace Caddy.
- **Every environment runs the custom image,** local staging included, from one Caddyfile, so that the Caddy checked in CI is the one production runs. Development runs no Caddy (D-44). Decided on 2026-12-16.
  - The DNS challenge is a global option (`acme_dns`). Caddy asks Let's Encrypt only for a public name: for `localhost` it issues a certificate from its own authority, so on local staging the option is never used.
  - The dynamic DNS block would update the real record from any machine it runs on, so it is not in the shared Caddyfile. The Caddyfile `import`s a file that each environment supplies as a Swarm config: the block on public staging and production, and on local staging a file that holds only a comment, because Swarm refuses an empty config.

**Staging comes in two:** local staging, `https://localhost:8443` on the development machine, signing in through the fake identity provider, checked in CI on every change; and public staging, the same stack under a real name on port 443 with Google sign-in, a stack of its own.

### D-07 — Protobuf with Connect

**Not yet tested:** a browser other than Chromium, and a real mobile network. The second can only be tested once something is deployed (D-47).

### D-09 — Designed for horizontal scaling from the start

**Keeping it honest.** "The rules above" are those of record 25 in `docs/adr/`.

- **Build to the rules above from the first line of code, and run one backend instance until rolling updates are built** (step 11 of D-51). Production first goes live with a deploy started by hand (step 12).
- **The number of backend instances is one setting, honoured in every environment:** development, tests and production. It is one everywhere except in the tests below. From step 11 the default is still one, and two running all the time is supported and tested (D-47).
- While there is one instance, a deploy causes a brief reconnect for anyone playing, which the liveness rules make harmless. From step 11 a deploy replaces the backend without interrupting games (D-47).
- **Two tests set the count to two.** Both are built long before production has a second instance and run only in the test environment.
  - With the streams (step 6 of D-51): two instances share one database, and a move made through one arrives on a stream held by the other. It is a Go test and needs no browser.
  - With the game room (step 7): the complete game in a real browser (D-41), with a player on each instance. It runs against local staging (D-44), where Caddy spreads calls across the two; the Vite dev server sends to one backend only. It runs in `scripts/test e2e`, in CI's `staging` job, and tells the backends apart by `docker service logs`.
  - Until step 11 they are the only checks that the rules above still hold; a rule broken unnoticed would otherwise surface only then, in code finished long before.

---

## Storage and transactions

### D-16 — Database tooling: pgx + sqlc + goose

**One schema file until go-live**

- Build the migration infrastructure from the start: the migration runner, its task-runner command, the CI step and the deploy step (D-47). All of it runs for real.
- **Before go-live, keep the whole schema in a single migration file** (`0001_initial.sql`). Edit that file directly when the schema changes. Never add a second file.
- `sqlc` reads the same file, so the schema is defined in exactly one place.
- To apply a schema change, drop the database and recreate it from the file. No data matters before go-live.
- **An edited file does not update a database that has already applied it.** `goose` records that migration 1 has run and will not run it again. Any environment deployed before go-live must have its database wiped when the schema changes.
- **At go-live, freeze the file.** From then on migrations are append-only: every change is a new numbered file, and the edit-in-place rule no longer applies.

**Why:** before go-live a chain of migrations records only the history of design changes, which nobody needs. A single file keeps the schema readable in one place while still exercising the migration path that production will depend on.

---

## API and connections

### D-20 — Error handling

---

## Game lifecycle and the lobby

### D-23 — Pregame: taking a seat

Built; nothing remains of it.

### D-24 — Pregame: the host, and how games end early

**Deferred:** renaming a game after creation.

### D-25 — Leaving, rejoining and watching

**Deferred:** handing a seat to someone else; showing players a count of watchers, which can be derived from open streams without storing anything.

### D-26 — Finished games

Built.

**Deferred:** "play again with the same players".

### D-28 — The lobby's lists and the lobby stream

Built, with each entry showing the game's creation time.

Do not paginate the lobby lists until they are long enough to need it.

### D-29 — Waiting-games list pushed by the server

Built; nothing remains of it.

---

## Testing

### D-41 — Required tests and the v2 scenario checklist

**Using the v2 scenario checklist**

- Treat `v2-reference/v2-test-scenarios.md` as the list to port from.
- As each area is built, go through its section and for every line either write the test or record why it no longer applies, so that dropping a v2 test is a decision and not an oversight.
- Start with engine rules, error codes, sign-up and admin rules, version handling, and waiting-games ordering.

---

## Process and operations

### D-44 — Task runner, toolchains and environment

- **No Caddy in development.** The Vite dev server proxies `/api` to the backend. Caddy runs only in staging and production. Staging is the whole stack in Docker on the development machine, from the production images and on Docker Swarm as production is, so Caddy's configuration is exercised there before it reaches production. It comes in two (D-06): local staging, started by `scripts/staging up`, and public staging. Every environment runs the same custom Caddy image (D-06).
- **Environment:** load it automatically from a git-ignored `.env` file in development. Commit an example file. Local staging has no env file: its settings are in the stack's files. Public staging and production take their values (the site's name, the OAuth client's id, the admin, the allowlist, whether the environment polls and which versions it accepts) from values stored in the swarm, not committed, because the repository is public and they hold the site's name and personal emails; an example of their file is committed (D-47). Credentials are in Swarm's secret store in every stack (D-47); local staging's are throwaway values that `scripts/staging` creates. Development and the tests read credentials from files too, as every environment does: throwaway ones, committed in `deploy/dev-secrets/`.

### D-46 — Continuous integration from the first commit

**Checks still to add,** each in the change that introduces what it checks:

- From stage three of D-47: a check that a migration removes nothing the deployed version's queries still use.

### D-47 — Deployment

**Three stages**

Build deployment in three stages. Each works before the next begins (D-51).

1. **Deploy by hand** (step 9 on public staging, step 12 on production). One backend. CI publishes the images, and a script started by hand pulls and deploys the version it is told to. The first version goes live this way.
2. **Deploy automatically** (step 10). A deployer in a container, built in two parts: started by hand, then polling the registry. A version tagged for release reaches its environment with no command run on the host. Still one backend, so each deploy still causes a brief reconnect.
3. **Rolling updates** (step 11). A deploy replaces the backend without interrupting anyone.

Stages two and three are more than the project needs; they are built to learn how they work (see the goals). All three are built and proven on public staging first, and production takes them on once they work there (D-51, step 12).

**Build stage one so that the later stages add to it and replace little.** The scaling rules (D-09) and graceful shutdown are followed from the start. Images are tagged by commit, one command builds them, CI publishes them, migrations are a separate step, and the frontend files are published to a volume; all five are what the later stages build on. Do not build any part of stage two or three early. **Docker Swarm is the one exception** (below): staging and production run on it from stage one, so that stage three configures what is already there and replaces nothing.

The sections from "Building" to "Publishing the frontend" describe stage one. Decided on 2026-12-12: Swarm from stage one, the version as the name of a tag, and a rollback as a new release. Decided on 2026-12-16: images built by CI and pulled, in place of building on the host; and the deployer, its modes and the hold of stage two.

**Building**

- **CI builds and publishes the images; a public environment pulls them.** On a merge to the main branch, once every test has passed, CI pushes the images to GitHub's container registry (GHCR), tagged by commit. Only local staging builds from the working tree.
  - They are the images the `staging` job tested, carried by artifact to a `publish` job, not built a second time. Base images are pinned by tag, so a second build could differ from what was tested.
  - Only the jobs that write to the registry hold `packages: write`: the one that publishes, and the one that adds a version's tag (below). Neither runs a build or a test.
  - **A tag in the registry is written once.** Publishing leaves a commit's tag that is already there as it is, or a second CI run on an old commit would replace the images that were tested. The same holds for a version's tag, and for Caddy's image, which is tagged by its Dockerfile's contents (D-06).
  - The backend, the frontend and Caddy are published. The fake identity provider never is: only local staging uses it.
  - Each image carries the label `org.opencontainers.image.source`. It links the package to the repository, and is how pruning knows this project's images (below).
  - **The images are public.** The repository is public and an image holds no secret, so a host needs no registry credential.
- **One command builds the images,** in CI, for local staging and in an emergency. It tags each with the exact commit and refuses a checkout with uncommitted changes unless given `--allow-dirty`, which tags the images `<commit>-dirty-<time>`, so no image claims a commit it is not. No image is ever tagged "latest".
- **The deploy script deploys images that exist and builds nothing:** the migration step, then the backends (D-09), then the frontend.
- **A clean, tested commit is the normal path, not a guarantee.** `deploy/deploy` accepts any image tag, so that an emergency release can be built from a checkout with local changes. Documents do not promise that a public environment runs only clean commits.
- **When the registry cannot be reached, a deploy started by hand goes on with the images on the host.** Only then: when the registry answers that it has no such image, the deploy is refused, or an untested commit could pass for a published one.
- **There are three ways to deploy, and all run the same deploy script:**
  - the deployer, by itself (stage two);
  - from the development machine, against the host's Docker over SSH (`DOCKER_HOST=ssh://`);
  - on the host over SSH, by starting the deployer's container by hand.
- **The script assumes nothing about where it runs.** Its last check runs in a throwaway container of the deployer's image on the host's network, where `127.0.0.1` is the daemon's host however the script reaches the daemon, and the request goes through the published port. Swarm's tasks are judged settled by the daemon's clock. Decided on 2026-12-17.
- **Each commit has a deployer image,** holding that commit's `deploy/` folder and published with its other images, so that the scripts match the images they deploy. It is run once for each deploy and exits; a host needs Docker alone, and no deployer ever replaces itself. Versions up to `v2026.12.6` have none. Decided on 2026-12-17.
- **One deploy at a time for each environment, whichever way it starts.** The lock is an object in the swarm, since the three ways share no file system: a Docker config with a fixed name, made when a deploy starts and removed when it ends. Docker refuses a second of the same name, so a second deploy stops and says the environment is busy. A deploy that is killed leaves it behind, and one command clears it.
  - Without it, a poll during a deploy by hand could start a second deploy and leave one version's pages with another's backend: the hold (stage two) is written only part of the way through a deploy.
- **Pruning.** On production the deployer removes unused images that carry this project's label, after a deploy that succeeded. The images of the previous deploy are kept, for a rollback while the registry is unreachable. The development machine is pruned by hand: its two stagings and every checkout share one Docker, so no script there can tell which images are unwanted. `scripts/staging reset` and the release test delete no images.
- **A published image is the proof that CI passed.** It replaces the release gate that asked GitHub's API about the commit's CI run: two checks of one fact can disagree. Decided on 2026-12-17.
- **A deploy does not pin images by digest.** Tags are written once, so a digest adds little, and Swarm replaces a service whenever its image's name changes, digest included: Postgres would restart when its tag was published again upstream, and Postgres and Caddy whenever the registry could not be reached. Decided on 2026-12-17.
- **A public environment's images have names of their own,** under the registry's prefix; local staging's have none. The development machine holds both stagings, so with one name a local build could pass for a published image while the registry is down. An emergency build asks for the public names.
- **A rollback is a new release on the earlier commit.** Give that commit a new version tag and deploy it as any other.
  - It names images already published, so what runs is exactly what ran before.
  - The deploy script compares the commit time stamped on the target backend's image with the one running. When the target's is older, the script reverses its order: the frontend first, then the backends. `main` is linear and only GitHub commits to it, by squash, so time order is commit order, and the deployer needs no git history. Decided on 2026-12-17.
  - It goes one deploy back only, and the database is never rolled back (stage three).
- **A second command runs the whole production stack locally** from the same images, as a check before deploying: `scripts/staging up`, local staging.
- **The version is the name of a git tag and lives nowhere else.** No file in the repository holds it and no build is given it.
  - Tags are date-based: `v2027.3.1` is the first release of March 2027 and `v2027.3.2` the second. `v2027.3.1-rc.1` is a candidate, for staging.
  - Every ordinary deploy has a tag, from stage one. Stage two changes only what starts the script.
  - **A release is a version tag pushed to GitHub.** CI adds the version to the images already published for that commit and rebuilds nothing, so what runs is what was tested. CI refuses a version on a commit that has no published images: one that changed only documents, or one whose tests have not all passed.
  - **Merging deploys nothing.** The version's tag is the decision to release: public staging takes any version, `-rc.N` included; production takes full versions only. A candidate goes to staging alone, and the full version on the same commit then goes to production with the same images. A separate `production` tag, moved in the registry, was the first design and was dropped: it would only repeat what the full version says.
  - **A version's git tag never moves.** A rule on GitHub stops `v*` tags from being changed or deleted.
- **Each backend knows its commit, and not its version.** The build stamps the commit into the Go binary, and a public endpoint returns it, so a deploy can be confirmed from outside. The version cannot be stamped: the images are built when a change merges, before any tag names that commit, and are never built again. The commit is not secret: the repository is public.

**Images and containers**

- **Containers in production:** Caddy, the backend (D-09), Postgres, and two one-shot steps: the migration runner and the frontend publish step. Only Caddy publishes ports; the others are reachable only on the private container network.
- **Backend image:** a multi-stage build that leaves a static Go binary in a minimal base image with no shell or package manager, running as a non-root user. The same image carries the server and the migration runner.
- **Every container runs as a non-root user** where its image allows it, not only the backend. Check Caddy, Postgres and the one-shot steps when they are built, and record any that cannot, with the reason.
- **Caddy image:** the custom build (D-06), in every environment. It holds no frontend files.
- **Frontend image:** the built frontend files and the means to copy them. It runs only as the publish step.
- **Postgres:** the stock official image, pinned to a version, with no changes (D-49). Give it a health check. In a stack no service waits for another (below), so it is the deploy script that puts the migration and the backends after it. Production has no test database.
- **Define each service once.** Staging and production share one stack definition, with a small file of differences. Development keeps Compose and `.env` (D-44). Decided on 2026-12-16:
  - Public staging and production share one file of differences, and each has its values (its name, its OAuth client), stored in the swarm and of whose file an example is committed: the two differ in values alone. Local staging has its own file, whose only additions are the fake identity provider and its own ports.
  - A check renders each environment with `docker stack config`, which needs no daemon and takes hundredths of a second, and fails on any difference outside a list of allowed ones. It runs in an existing CI job, not a new one.
- **Give each container only the variables it needs** (D-44).
- **Two database roles.** An owner role changes the schema and is used only by the migration runner. The backend connects as a restricted role and never holds the owner's credentials.

**Docker Swarm**

- **Staging and production run as a Swarm stack on one node, from stage one.** Swarm performs the rolling update of stage three itself. Adopting it only then would replace the stack that the first version went live on.
- **Condition, met on 2026-12-13 but for one check on production:** a spike had to answer three questions, with Compose as the fallback. Its findings are in `docs/setup/deployment-stream.md`, and its files on the unmerged branch `spike-swarm`.
  - The one-shot steps (the migration and the frontend publish) work as Swarm jobs that run again on each deploy and whose result a script can wait for. Passed.
  - Streams during a rolling update: with the backends updated start-first, every stream moved to a ready task within about 20 ms of the stop signal, no call failed, and none reached a task after its stop signal, with Caddy pointed at the service's name. Passed.
  - Whether Caddy, with its ports published in host mode, sees callers' addresses, which the rate limits key on, cannot be shown on the development machine, whose Docker Desktop hides them. It is the first check on production. If it fails there, Caddy runs outside Swarm, in front of the stack; Swarm stays.
- **The deploy script holds the order of a deploy:** migrate, update the backends, publish the frontend. A stack file ignores `depends_on`, and a stack deploy runs every job in the stack beside its services' updates, so the stack cannot express it. Each one-shot step is therefore a stack of its own, deployed by the script, which waits for the job's result.
- **Credentials live in Swarm's secret store, in every environment.** A container reads each from a file named by a variable ending in `_FILE`, so `docker inspect` shows no value. The backend reads a credential only from its file, so local staging exercises the path production uses. Other settings stay plain variables.
- **Keep a copy of every credential off the host,** somewhere safe. Swarm holds the only other one.
- **Production may run on a host that an external party provides,** so how much of it this project controls can vary. Ask little of the host, have a deploy touch only this project's containers and images, and have a fallback for whatever a host may refuse.
  - **Always needed:** Docker with Swarm on, which changes the Docker daemon for everything on the host; leave to run a container that controls Docker, which amounts to control of the host; outbound HTTPS; and ports 80 and 443 reaching Caddy.
  - **Nothing more is set up on the host** than `docker swarm init` and the firewall: no scheduled job, no service outside Docker, no tools. Everything else is in the deployer's container.
  - **No inbound call to deploy:** the deployer polls.
  - **No SSH to the host's Docker from outside:** deploy with the deployer's container, on the host.
  - **No automatic deploys:** the deployer is started by hand for each one.
- **Each environment's values have one authoritative copy,** whichever way a deploy starts. With a copy on the host and another on the development machine, a deploy from the older one would quietly undo a change to the allowlist. It is a Docker config in the swarm, which every way of deploying reaches through Docker and which, unlike a secret, can be read back. A value is taken literally and never run. Decided on 2026-12-17.

**Migrations**

- **Run migrations as an explicit step** before the backends restart, never implicitly at backend start-up. A migration that fails then does so before any instance has restarted. A backend that finds migrations missing exits.
- The step is automatic: it is part of the deploy script, not something to remember.
- Leave locking to `goose` (D-16). Write no lock, retry or backoff code.
- Before go-live the schema is a single file edited in place (D-16), so on a deployed environment this step means recreating the database whenever the schema has changed.

**Publishing the frontend**

- **Caddy serves the frontend files from a Docker volume,** mounted read-only. The deploy writes nothing to the host's own filesystem.
- **A one-shot publish step is the volume's only writer.** It runs from the frontend image with the volume mounted: it copies the new files in, replaces `index.html` last, removes old assets, and exits. If it fails part-way, the previous page is still being served and its files are still there.
- **Files accumulate.** Each build names its assets by a hash of their contents, so new files sit beside old ones and replace none. A page loaded before a deploy can still fetch its own files afterwards.
- **Everything a page depends on gets a hashed name.** Import it through the build. A file in Vite's `public` folder keeps one name in every build, so each publish overwrites it and an older page receives the newer copy. Put there only what is safe to share across every build, such as the favicon; never card images or translations.
- **The publish step always copies explicitly.** Docker fills an empty volume from an image once, when the volume is first mounted, and never updates it.
- **The volume holds nothing that cannot be rebuilt.** If it is damaged or in doubt, remove it and run the publish step again; pages loaded from an earlier build then need a reload. It needs no backup, and it is not state (D-09).
- **The publish step runs last in a deploy,** after the backends have restarted, so a newly loaded page is not answered by a backend older than itself. In a rollback it runs first, for the same reason.
- **Caching:** `index.html` is never cached. Hashed assets are cached for a long time.
- **A request for an asset that does not exist answers 404,** not the fallback to the app page (D-06).
- **Remove a build's files once it has been replaced for 30 days.**
  - Count from the publishing of the build that replaced it, not from its own. Otherwise a build that had been current for two months would lose its files at the next deploy, under pages loaded that morning.
  - Never remove the current build's files, however old.
  - Builds share files: one whose contents did not change keeps its name. Remove a file only when no kept build lists it.
  - A file's modification time records when it was last part of the current build. Each publish dates the replaced build's files to now, writes the new build's, and removes every file dated more than 30 days ago. The volume also holds the list of the current build's files; without it, every file there counts as replaced just now. Nothing else holds this, and it is rebuilt with the volume. Decided on 2026-12-17, in place of a list for each build with the time it was replaced, which gives the same result with more to write and prune.
- **A missing file is harmless.** A page that asks for one of its own files and gets 404 shows a screen asking the user to reload. That screen is part of the page's main file, never fetched on demand, or it could itself be missing.
  - The 30 days are therefore a courtesy, not a guarantee, and the exact figure matters little.
  - Removing a build's files when it falls below the compatibility number (stage three) was considered and rejected. It is safe, but that number rarely moves, so the age rule is needed regardless and a second rule would add little.

**Why a volume:** with the files in the Caddy image, every frontend change would replace Caddy and drop every connection, and a page loaded before the deploy could no longer fetch its own files. One directory per build, switched by a symbolic link, was considered and rejected: the switch hides the earlier build's files from pages still using them unless a further rule keeps them reachable, and accumulating needs no such rule. The volume is built in stage one so that frontend delivery is built once.

**Why:** rolling back becomes "run the previous image". v2 tagged images only "latest", so there was nothing to roll back to; the fault was the missing tags, not where the images were built. v2's development and production compose files were separate copies and had drifted: they created the database with different collations. Its backend container was given the Postgres superuser and owner passwords. Every worker, and every test process, ran the migrations at start-up, which took about 1,000 lines of supporting code to make safe.

**Stage two: automatic deployment**

- **The deployer is a container that runs the deploy script.** It is built in two parts, each working before the next begins:
  1. **By hand:** a person starts the version's deployer on the host for one deploy; it deploys its own commit and exits.
  2. **Polling:** a container of the deployer's image stays up, looks at the registry on a schedule and, for a new version, starts that version's deployer as a container of its own.
- **Each deployer is set to poll or not.** A host that allows no automatic deploy does not.
- **It follows the highest version its environment accepts** (stage one), and deploys when that version's commit is not the one running. A candidate comes before its full version. A rollback is the highest version like any other, so it needs no case of its own.
- **CI holds no credential that can change an environment.**
- **The deployer is optional.** A fault in it never stops a deploy from the development machine.
- **The hold: a deploy started by hand stops automatic ones.** Otherwise the next poll would undo it.
  - Every deploy writes a label on a service that says how it was started. The value comes through a variable in the stack file, because `docker stack deploy` overwrites labels set any other way.
  - The default is `manual`, so that a way of deploying that says nothing holds. Only the deployer's automatic paths write `automatic`.
  - While the label is `manual` the deployer starts nothing by itself, and says so in its log. A command of the deployer, `resume`, lifts the hold.
- **Each version is started automatically once,** whether by the next poll or a restart of the poller, so a version that failed is never tried again automatically. The poller records a version in the swarm before it starts that version's deploy, and never starts a recorded version (ADR 52). A newer version, or a person, starts the next deploy. Nothing is rolled back automatically.
  - Most failures leave the old version serving: a failed migration changes nothing, and a new backend that never becomes healthy replaces none. There are two exceptions. A broken Caddy or Postgres takes the site down, because the old one stops first. And when only the last check of the site fails, the new version is already live.
- A deploy happens when a version is tagged, whoever is playing. With one backend that is a brief reconnect each time (D-09), accepted until stage three.
- **Nothing sends a message when an automatic deploy fails or holds.** The deployer's `status` command and the poller's log say what happened, and the last automatic deploy's container is kept for its exit code and log. Whoever pushed the version's tag decided to release moments before and can look. Rejected: the release job watching the site's version endpoint (it needs the site's name stored at GitHub, and fails falsely while public staging's machine is asleep or a hold is on); a message sent by the poller, by email or a webhook (a credential on the host and an outside service, for a site with one operator), weighed again at step 12. Decided on 2026-12-18.

**Why not an existing updater:** Watchtower and tools like it replace a running container when its image changes. They do not run a deploy in order: the migration and publish steps are one-shot steps they never see. The order of a deploy and stopping on failure are in the deploy script whatever starts it, so what stage two writes is only the trigger.

**Why CI builds and not the host:** what runs is then what was tested; a host needs no checkout, toolchain or build cache; and images need no cleaning up by rules that must tell several environments' builds apart. Building on the host was the first design for stage one, and was light enough; the cleaning up is what it cost.

**Why polling:** polling needs nothing inbound, so it works on every host. Having CI deploy over a connection to the host, or run on the host, stays rejected: the first gives CI a credential that can change production; the second runs whatever a workflow says on the production host, from a public repository.

**Why a container and not a service of the host:** a systemd unit or a scheduled job would have to be installed on a host that may not be this project's, and would not be removed with the rest.

**Stage three: rolling updates**

- **With Swarm in place from stage one, this stage is configuration and proof.** Swarm's rolling update performs the switch described next; the spike bore it out.
- A deploy starts a backend on the new version and waits for it to report ready before the old one is told to stop. The old one shuts down gracefully, and its streams reconnect to the new one at once.
- **One backend is the default, and a second exists only during a deploy,** started first. Two running all the time is supported, and is tested and confirmed to work with no fault, but is not the default. Caddy spreads calls across the two and sends none to an instance that is not yet ready or is stopping. This is where production first relies on the scaling rules (D-09).
- **Old and new backends share one database during a deploy.** A migration must leave the schema usable by the version still running. The same holds for anything else both versions read.
- **A migration removes a column or table only when the backend of the previous deploy had already stopped reading and writing it.** Adding is always safe; removing waits one deploy. All migrations still run before the backends, as in stage one.
  - Only backends matter to this rule. A page never sees the schema; it sees the API, and the backend answers from whatever schema it has.
  - At most two backend versions ever run together, and only for the length of a deploy. Pages are different: a tab can stay open for days.
  - CI checks the rule (D-46): it compiles the deployed version's queries against the changed schema with `sqlc` (D-16) and fails if any no longer compiles. The previous deploy is the commit of the highest full version, not the main branch: several merges may wait between two deploys, so the check takes its queries from that version. No database runs and no earlier backend is built. Confirm when building it that `sqlc` can take its queries from one commit and its schema from another (O-37 in `open-items.md`).
  - The check cannot see a column that keeps its name and changes its meaning. That rests on review.
  - Take a dump of the database immediately before a migration that removes anything. It guards against a mistaken removal. It is not a way to roll back: restoring it loses every game played since.
- **A page is never newer than a backend that may answer it.** The frontend is published only once every backend is on the new version. A rollback goes the other way: the frontend first, then the backends.
- **A page older than the backend works by default.** The check for protobuf changes that would break existing clients (D-46) keeps every page ever published working, across any number of deploys. That check sees the shape of the API, not its meaning: a field that keeps its shape and changes what it means is caught only in review.
- **The backend refuses a page that is too old, for the rare change that must break older pages.**
  - One compatibility number, a whole number, is kept in one place in the repository and built into both the page and the backend.
  - Each page sends its number with every call, streams included. A backend refuses a call whose number is lower than its own, or that sends none, with `CLIENT_TOO_OLD` (D-20), and the page shows the screen asking the user to reload.
  - The number does not move with each deploy. A change that must break older pages adds one to it in the same pull request. That one edit marks every page built from then on as compatible and makes the new backend refuse the rest, so neither half can be forgotten.
  - The lint compares the API's definitions with the base commit's from the moment the number exists, not from go-live, and a raised number is its only override (ADR 53).
  - It is built in, not a runtime setting. It states what that build can serve, so during a deploy each backend rightly enforces its own.
  - It is not the project's version (stage one), which is for people and names a release.
  - A window of "the current version and the one before" was considered and rejected: with frequent deploys it would turn away a tab a few hours old when nothing had broken.
  - Each page also sends its build id (below). Log both with each request (neither is personal data), so the effect of raising the number can be seen beforehand. The build id is only logged, and only when well formed; it refuses no request.
- **Tell an open page when a different one has been published** (ADR 56).
  - Each production page carries a build id in `index.html`: the first 12 hex characters of the SHA-256 of the built page. The page names its files by hashes of their contents, so the id changes exactly when the page does; a release that changes only the backend prompts nobody. Not the commit, which would prompt every page at every release. Nothing sets it by hand.
  - The page reads the published id by fetching `/` itself, uncached: it holds the id of exactly the page a reload would load. Not a separate file written by the publish step, which could disagree with the page while the two are replaced.
  - The page reads it when a stream reconnects and on a wake-up (the tab becoming visible, or the browser coming online), and at no other time: no timer. A deploy publishes the page last, so its own reconnect comes too early; a tab kept in front is prompted at its next wake-up or reconnect, and is accepted.
  - If the id differs from its own, it shows a prompt to reload, which the user may put off for that id. The page never reloads itself, so nobody is interrupted during a hand.
  - "Differs", not "is newer": after a rollback, pages loaded from the withdrawn build are prompted too. Build ids therefore need no order.
  - The prompt is the everyday case, where the old page still works and the user may carry on. The refusal above is the rare case, where it cannot.
  - The build id comes from the page, not from a header on the backend's responses: the question is about the frontend, and a backend's answer would change back and forth during a deploy.
- **Rolling back is running the previous images,** frontend first, as a new release (stage one). The database stays as it is; no migration is ever reversed.
  - One deploy back always works: the removal rule means the previous backend depends on nothing the current schema lacks, and a backend accepts a schema newer than it expects.
  - Further back is not supported. Fix the fault and deploy forward.
  - The guarantee holds only while the removal rule is followed. Rehearsing each rollback against a copy of the database was considered and rejected as more machinery than the project warrants.
- **Prove it:** deploy while a game is in play and confirm that nobody is disconnected for longer than a stream takes to reconnect and that no move is lost.
- **Not decided:** whether to accept that replacing Caddy or Postgres interrupts every connection (O-32 in `open-items.md`).

**Why three stages:** each adds one new thing to something already working, so a fault has one place to be. A playable game in production comes first because nothing else is worth deploying carefully until it exists. Automatic deployment comes before rolling updates because a rolling update is a longer deploy procedure: building it by hand first would mean building it twice.

### D-49 — No TLS between backend and Postgres on one host

- Do not encrypt the connection between the backend and Postgres while both run on the same host's private container network. Do not carry over v2's private certificate authority, custom Postgres image or certificate scripts.
- **Require `sslmode=verify-full` whenever the database is on a different machine from any backend.** A managed database supplies the certificates. For a self-hosted one, give Postgres a single long-lived self-signed certificate that the backend trusts directly; no certificate authority is needed.

**Why:** on one host, anyone able to read traffic on the private network already has root and can read the database files directly, so encryption there protects nothing. The scaling rules (D-09) may later put backends on other machines; the second rule covers that.

### D-50 — Observability: logs

- Structured logs, one line per request, carrying the trace id. Let the container runtime keep them, with a size limit.

### D-51 — Build order

Each step ends with something that runs.

1. **Skeleton:** repository, CI and task runner (D-46, D-44), so every later step is checked.
2. **Streaming spike:** a throwaway Connect stream from browser through Caddy to Go. This is the condition attached to D-07. Done; the condition is met.
3. **Engine,** with its property tests. It depends on nothing.
4. **The AI player interface and a random player.** Enough for every later step to have AI seats that move.
5. **Storage and transactions:** schema, loader, the one-move transaction.
6. **API and auth:** RPCs, streams, sign-in, and the test of a stream across two instances (D-09).
7. **Frontend:** layout function first, then the game room, then the lobby and the rest. The complete game in a real browser against two instances (D-41) comes with the game room.
8. **AI players and simulator:** the shared facts, Reckoner, the three players ported from v2 and the difficulty levels.
9. **Deployment by version on staging** (D-47): everything of stage one that needs no production host, built and proven on public staging. One backend, on Docker Swarm; images published by CI and pulled; a script that is given a version tag; the commit stamped into the backend and the endpoint that returns it; the order of a rollback; and the removal of a replaced build's files.
10. **Automatic deployment** (D-47): the deployer, started by hand, then polling. A version tagged for release reaches public staging with no command run on the machine. Still one backend.
11. **Rolling updates** (D-47, D-09): deploys that interrupt nobody, on public staging, with one backend updated start-first and with two running all the time. Swarm is already in place, so this is configuration and proof.
12. **Production:** the production host is set up, with the check Swarm's spike left for it, and the first version goes live there with a deploy started by hand. Then steps 10 and 11 are confirmed there, and the deployer prunes old images after a deploy.

Steps 1 to 9 and 12 produce the working game. Steps 10 and 11 are learning goals (see the goals). Each of steps 9 to 11 starts only when the step before it works on public staging.

**Why production comes last:** on 2026-12-16 the production host could not be reached. Public staging runs the same stack, deploy script and file of differences as production, so building all three stages there first loses nothing, and production then confirms work already proven rather than hosting its first attempt.

**Accepted costs**

- Until step 11 works in an environment, every deploy there briefly disconnects anyone playing. The liveness rules make this harmless.

- Nothing is playable in a browser until step 7. A thin end-to-end slice after step 3 was considered and rejected: it would build on an engine and API still in motion, and the spike in step 2 already covers the riskiest integration.
- From step 4 to step 8 the only AI player chooses at random, so games against it show that the game works, not how it plays.

**Why the AI players come after the frontend:** no step before them needs an AI that plays well, so building them first would only delay a playable game. Personalities must also be obviously different to a person (D-01), which the simulator cannot show; with the frontend built, candidates can be played against as well as measured.
