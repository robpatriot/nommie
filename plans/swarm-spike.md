# Swarm spike

## Goal

Decide, by experiment, whether staging and production run on Docker Swarm
or fall back to Compose. Deployment is planned on Swarm from its first step
on the condition that a throwaway spike answers three questions:

1. Do the one-shot steps of a deploy (the migration and the frontend
   publish) work as Swarm jobs that run again on each deploy, and whose
   result a script can wait for?
2. Does Caddy, with its ports published in host mode, see callers'
   addresses? The rate limits count by them.
3. How do streams behave during a rolling update, and does Caddy stop
   sending to a task that is draining?

The unit gathers the answers, with the smaller points listed below, and
records them in the documents. It builds nothing that is kept: the staging
stack and step 9 of the build order are designed afterwards, from the
findings. Nothing but documents reaches `main`.

## Acceptance criteria

A spike has no behaviour to test. Each criterion is a finding recorded in
`docs/setup/deployment-stream.md`, backed by a command or script on the
`spike-swarm` branch that produces the evidence again.

Each of the three questions has a pass condition. A question that does not
meet it is still answered: the finding says what happened and what a
workaround would cost.

1. **Jobs.** Recorded: how each one-shot step is declared, the exact
   commands by which a script runs it again on a second and a third deploy,
   and how the script learns that it succeeded or failed. Shown for both a
   run that succeeds and one made to fail (the migration pointed at a
   database that does not exist). *Passes if* a shell script can run each
   step again on every deploy and stop the deploy on a failure, using only
   the Docker command line and a wait of at most a simple loop.
2. **Addresses.** Recorded: the address Caddy reports for a caller, on the
   production host, with the port published in host mode and, for
   comparison, through the ingress network; for a caller on the host's own
   network and, if agreed (open question 3), a caller from the internet.
   *Passes if* in host mode Caddy reports the caller's own address in each
   case tried.
3. **Rolling update.** Recorded, for each way of pointing Caddy at the
   backends (decision 6), with one replica and with two, updating
   start-first: when each open stream ended relative to its task being told
   to stop; how long the page took to hold a working stream again and which
   task it reached; how many unary calls made every 100 ms throughout
   failed, and with what status; whether any call or new stream reached a
   task after it was told to stop, and how it was answered; and whether the
   old task exited within its ten seconds. A stream is *working* when the
   first bytes of its response body have arrived with status 200; a
   request that starts and is answered "unavailable" is not. *Passes if* at
   least one arrangement gives, with two replicas, no failed unary call and
   streams that are working again on another task within two seconds of
   ending. Task 8 names the source of each measurement.
4. **Smaller points,** each recorded with its evidence:
   - how `docker stack deploy` combines two `-c` files (a base and a file
     of differences): maps, lists such as `environment` and `ports`, and
     scalar values; and whether anything the stack needs is refused because
     a stack reads the older version 3 format. If the combination is not as
     wanted, the same for `docker compose config` used to merge first;
   - what `docker stack deploy --detach=false` waits for, for a service and
     for a job, and its exit status when a service's update fails;
   - what happens when the whole stack starts at once with nothing ordering
     it, as after a restart of the host: how many times the backend exits
     and is restarted before it stays up, and how long that takes with
     Swarm's default restart policy;
   - that a task can be probed for readiness in an image with no shell, and
     by what means (decision 5);
   - after `docker swarm init` with autolock off, which of ports 2377, 7946
     and 4789 listen, on which addresses, and the `init` arguments that
     keep them off every address but loopback, if any do;
   - that Compose projects on the same daemon are undisturbed by Swarm:
     `scripts/test backend --integration` passes with the swarm active.
5. **A verdict is proposed and agreed.** The summary states for each
   question whether it passed, and recommends Swarm or Compose. The
   documents state the verdict only once it is agreed.
6. **Nothing is left running.** On both machines the spike's stack,
   volumes, networks, images and secrets are removed. `docker stack ls`
   shows no spike stack.
7. `scripts/check-doc-paths` passes, and on `swarm-spike`
   `git diff --stat $(git merge-base HEAD origin/main)` names only files
   under `docs/`, apart from the plan.

## Decisions

None is marked ADR. The record for Swarm on one host, or for the fallback,
is written when step 9 is built, since a record describes what was built.

1. **Two places.** Questions 1 and 3 and the smaller points are answered on
   the development machine. Question 2 is answered on the production host.
   - *Reason:* the development machine runs Docker Desktop (Docker 29.10.1,
     inside WSL2). Its own network layer stands between a caller and every
     container, so whatever address Caddy saw there would say nothing about
     production. The production host is the only place the answer counts.
   - *Rejected:* a temporary Linux machine (nothing touches production, but
     the home router is still untested and someone must provide it);
     leaving the question to step 9 (Swarm would be chosen with one of its
     three conditions untested).
   - *Consequence:* `docker swarm init` runs on the production host during
     the spike, beside whatever runs there now. It changes the daemon and
     does not disturb running containers. Only a stock Caddy on two spare
     ports is deployed there; no part of this project's stack.

2. **The real server plays the backend, signed in through the fake
   identity provider.** The spike builds `cmd/server` and `cmd/migrate`
   into a throwaway image and runs the real migration and the real
   shutdown.
   - *Reason:* question 3 depends on how the real server stops (it ends
     its streams, answers new ones "unavailable", and exits within ten
     seconds) and on its readiness endpoint. A stand-in would show how
     Swarm and Caddy behave and leave the real server untested until
     staging.
   - *Rejected:* the stand-in server of the `spike-streaming` branch
     (quicker, but answers a different question); both in turn (the largest
     spike, for little more).
   - *How sign-in works in the spike, and only there:*
     - `cmd/fakeidp` refuses any address but loopback, and stays as it is.
       The spike has a wrapper of its own, `spike/fakeidp/main.go`, that
       calls `fakeidp.New` from `internal/fakeidp` and listens on every
       address of its container. It runs as one replica: each provider
       makes its own signing key. Its client id is `nommie-spike`, its
       secret `nommie-spike-secret` and its redirect URL
       `https://localhost:8443/api/auth/callback`; the backends are given
       the same id and secret as `GOOGLE_CLIENT_ID` and
       `GOOGLE_CLIENT_SECRET`. Its image has a Dockerfile of its own.
     - The browser and the backends must reach the provider at one URL.
       That URL is `http://fakeidp:8091`: the backends resolve the service
       name on the stack's network, the service publishes port 8091, and
       the browser is started with
       `--host-resolver-rules=MAP fakeidp 127.0.0.1`.
     - `PUBLIC_URL` is `https://localhost:8443`, served by Caddy with
       `tls internal`; the browser ignores the certificate warning. The
       server accepts a plain `http` issuer because the site is on this
       machine (`internal/config/config.go`, `validIssuerURL`).
     - None of this is a decision for staging. How staging signs people in
       stays with the staging stack's design.

3. **The throwaway files live under `spike/` on a pushed branch,
   `spike-swarm`, that is never merged.** The unit's branch, `swarm-spike`,
   carries this plan and then a pull request of documents alone.
   - *Reason:* the staging stack's design can read stack files that are
     known to work. The streaming spike did the same with
     `spike-streaming`.
   - *Rejected:* keeping the files outside the repository and deleting
     them (the staging design would start from prose).
   - *How:* while the spike runs, `spike/` is untracked in the working tree
     of `swarm-spike` and is never added to that branch. After approval the
     steps under "Tasks, after approval" put it on `spike-swarm`.
   - `spike/` is inside the Go module, so its Go programs can import
     `internal/` packages. It has no `go.mod` of its own.
   - The branch is deleted once the staging stack is built. That is the
     back end track's to do and to record, not this unit's.

4. **No tests, no code review, and none of the checks for code.** Only
   documents merge, and a change to documents alone needs neither. The
   checks made are those of criterion 7 and the integration run of
   criterion 4.

5. **Readiness is probed by a small program of the spike's own,**
   `spike/probe/main.go`: it requests `/readyz` on the address given and
   exits 0 or 1. It is copied into the throwaway backend image and named in
   the service's `healthcheck`.
   - *Reason:* the backend image has no shell and no `curl`, and a
     start-first update is only as good as Swarm's knowledge that the new
     task is ready. Without a health check a task counts as ready when its
     process starts.
   - The finding to carry forward is that the real image needs such a
     means. Whether it is a separate program or a mode of the server is for
     the design of step 9 or of the staging stack.

6. **Two ways of pointing Caddy at the backends are compared.**
   - *By the service's name:* `reverse_proxy backend:8080`. The name
     resolves to one virtual address, and Swarm spreads connections across
     the tasks.
   - *By the tasks' own addresses:* Caddy's dynamic upstreams, reading the
     `A` records of `tasks.backend` with a refresh of about a second, an
     active health check on `/readyz` and a short `lb_try_duration` so that
     a refused connection is tried on another task.
   - *Reason:* the first leaves the choice of task to Swarm and the second
     to Caddy, and which of them stops sending to a draining task soonest
     is what question 3 asks. Other arrangements are tried only if both
     fail the pass condition, and the plan's notes then say which.

7. **Stock images but for the backend.** Caddy is `caddy:2` with no plugin,
   Postgres is `postgres:18.7`, and the publish step is a small image
   holding `web/dist` and a `cp`. The publish step copies the files into a
   volume and replaces `index.html` last. The rule that removes builds
   after 30 days is not built.

8. **Settings are plain variables in the spike.** Swarm's secret store and
   `_FILE` variables are not exercised: the server does not read `_FILE`
   variables yet, and the secret store is not among the questions.

9. **A rolling update is triggered as a deploy triggers one.** The backend
   image is built once and tagged twice, `nommie-spike-backend:a` and
   `:b`; a deploy that names the other tag is the update. Images are local
   to the node, never pushed. `stop_grace_period` is 15 seconds, above the
   server's ten.

10. **Swarm's state afterwards follows the verdict.** On the development
    machine the swarm stays active if Swarm is chosen, since staging will
    need it, and is left (`docker swarm leave --force`) if not. On the
    production host see open question 4.

11. **A failed question stops the work.** If any pass condition is not
    met, the findings so far and the cost of a workaround are reported and
    the verdict is raised before any document is changed. Falling back to
    Compose contradicts recorded decisions, and is never chosen alone.

## Affected

Changed on `swarm-spike` (the pull request):

- `docs/setup/deployment-stream.md`: the section "First: the Swarm spike"
  becomes the findings: each answer, the working fragments of the stack
  file and of the deploy script worth carrying, what was learned the hard
  way, and what comes next. The sentence saying that `backend-stream.md`
  does not yet mention the spike is out of date and goes. The points under
  "Step 9" that the spike settles are updated in place.
- `docs/rewrite/decisions.md`: in D-47, under "Docker Swarm", the spike's
  outcome, in the manner of D-07's "Condition, now met"; in D-51, step 9's
  "once a spike has confirmed it". Any statement the findings contradict is
  corrected in the same change.
- `docs/rewrite/open-items.md`: only if a finding bears on O-32 (whether
  two backends always run), and then only its background.
- `docs/setup/handover-to-claude-code.md`: the deployment track's status
  line and the order of work, nothing else.

Created on `spike-swarm` only, under `spike/`:

- `README.md`: what the spike is, how to run each experiment, and that the
  branch is never merged and its findings are in the documents on `main`.
- `Dockerfile.backend`, with `Dockerfile.backend.dockerignore` so that the
  build does not send `web/node_modules` to the daemon;
  `Dockerfile.frontend`; `Dockerfile.fakeidp`.
- `fakeidp/main.go` and `probe/main.go` (decisions 2 and 5).
- `stack.yaml` and `stack.local.yaml` (the base and a file of differences),
  the Caddyfiles for the two arrangements of decision 6, and `deploy`, a
  shell script that holds the order: migrate, update the backends, publish.
- `watch/`: a Playwright script with its own `package.json`, and a shell
  loop for the unary calls (task 8).
- `address/`: the stack file and Caddyfile for the production host.

Must not change:

- Any file outside `docs/` on `swarm-spike`. In particular `cmd/`,
  `internal/`, `deploy/`, `scripts/`, `justfile`, `web/` and `.gitignore`.
- `docs/setup/backend-stream.md`: it belongs to the back end track.
- `docs/adr/`.
- The development Postgres: the Compose project `nommie` and its volume.
  The spike's Postgres is a service of its own stack with its own volume.
- Ports 5173, 8080, 8081 and 5432 on the development machine, which
  development uses. The spike publishes 8443 (Caddy) and 8091 (the fake
  identity provider).
- On the production host: every container, volume and network already
  there.

## Open questions

All four concern the production host and are asked before task 11, not
before the work on the development machine starts.

1. How is the production host reached: by a shell opened from this session
   (and then by what command), or by commands handed over to be run there
   and their output handed back? The calls from another machine are made
   by hand in either case: the session gives the `curl` command or the
   address to open, and is given back what was answered.
2. What on the production host uses Docker now, and which two ports are
   free for the test? Confirm `docker swarm init` there before it is run.
3. May a spare port be forwarded on the router for a few minutes, so that
   a caller from the internet (a phone on mobile data) is tried as well as
   one on the host's own network? Without it the router's behaviour stays
   for step 9 to check, and the finding says so.
4. After the test, is the swarm on the production host left active, or
   left (`docker swarm leave --force`) until step 9?

## Tasks

On the development machine:

- [ ] 1. `gh pr list --state open` and report. Record the versions in use:
  `docker version`, and the tags the `caddy:2` and `postgres:18.7` images
  resolve to.
- [ ] 2. `docker swarm init --advertise-addr 127.0.0.1 --listen-addr
  127.0.0.1:2377`, with autolock off (the default; confirm with
  `docker info`). Record which of ports 2377, 7946 and 4789 listen and
  where. If a later task shows that a single node does not work this way
  (a service that cannot start or cannot be reached), record that, leave
  the swarm, run a plain `docker swarm init`, record the ports again and
  carry on with it. The swarm that works is the one kept for the rest of
  the spike and for decision 10. Run `scripts/test backend --integration`
  once, with the kept swarm active and the spike's stack deployed (after
  task 5).
- [ ] 3. Write the two Go programs and the two Dockerfiles; build
  `nommie-spike-backend:a` and `:b`, the fake identity provider's image and
  the frontend image (after `pnpm --dir web build`). The backend image is a
  multi-stage build ending in a minimal base with no shell, running as a
  non-root user, holding `server`, `migrate` and `probe`.
- [ ] 4. Write `stack.yaml` and `stack.local.yaml`: Postgres, the backend
  (health check by `probe`, `TRUSTED_PROXIES=private`, start-first
  updates one task at a time), Caddy (forwards `/api` alone, serves the
  frontend volume read-only), the fake identity provider, and the two jobs.
  Split the settings between the two files so that a map, a list and a
  scalar are each overridden once. Record how they combine (criterion 4).
- [ ] 5. Deploy the whole stack at once, before any migration has run.
  Record the start-up finding of criterion 4: the backend's exits and
  restarts until the migration job has succeeded.
- [ ] 6. Jobs (criterion 1). Find the declaration and the commands by
  which `deploy` runs the migration and the publish step again on each
  deploy and waits for the result; try `--detach=false` first. Show a
  second and a third deploy, and a failing migration stopping the deploy.
  If a job cannot be made to serve, try the step as a plain container
  attached to the stack's network and record that as the workaround.
- [ ] 7. Record what `--detach=false` waits for on a service, and the exit
  status when an update fails (deploy a backend tag that does not exist,
  or one whose health check never passes).
- [ ] 8. Write `watch/`. The Playwright script starts Chromium with the
  resolver rule of decision 2, signs in through the fake identity
  provider's page and stays on the home page, `/`, which holds the
  `WatchUser` stream open. Through Chromium's DevTools protocol it prints
  with a timestamp, for every request to `WatchUser`: its start, its
  status, the first bytes of its body (`Network.dataReceived`), and its end
  or failure. The shell loop posts `{}` as JSON to
  `/api/nommie.v1.UserService/GetMe` every 100 ms and prints the time and
  the status; signed out, an answer of "unauthenticated" still shows that a
  backend answered, and a 502 or 503 that none did. The other sources:
  - *when a task was told to stop, and when it exited:*
    `docker events --filter type=container`, whose `kill` event carries
    the signal and whose `die` event the exit code;
  - *which task answered a call or a stream:* the server logs one line for
    each request when it ends, with its path, status and duration
    (`cmd/server/handler.go`, `logRequests`), and
    `docker service logs --timestamps backend` names the task before each
    line. A request's start is its end less its duration. The loop sends a
    different `X-Trace-Id` (32 lower-case hex characters) with each call,
    which the line carries, so a call is matched to its task;
  - *a call or stream that reached a task after it was told to stop:* a
    request line of that task that starts after its `kill` event.
- [ ] 9. Rolling updates (criterion 3): for each arrangement of decision
  6, with one replica and with two, deploy the other image tag with the
  watchers running, three times each, and record the measurements.
- [ ] 10. If every pass condition so far is met, go on. If not, stop as
  decision 11 says.

On the production host:

- [ ] 11. Ask the four open questions. Then `docker swarm init`; deploy
  the `address/` stack: stock Caddy answering every request with the
  address it sees (`respond "{remote_host}"`), published on one agreed
  port in host mode and on the other through the ingress network. Call
  both from another machine on the host's network and, if agreed, from the
  internet. Record the answers (criterion 2). Record which Swarm ports
  listen there and whether any is reachable from another machine.
- [ ] 12. Remove the stack from the production host and leave the swarm as
  open question 4 was answered. Confirm that the containers that were
  running before still are.

Finishing:

- [ ] 13. Remove the spike's stack, volumes, images and networks from the
  development machine. Delete build output under `spike/` that git would
  not track (`node_modules`, compiled programs), so that only the files
  meant for `spike-swarm` remain.
- [ ] 14. Report the findings and the proposed verdict, and agree the
  verdict (criterion 5).
- [ ] 15. Write the documents listed under "Affected". Run
  `scripts/check-doc-paths`. Apply decision 10 to the development machine.
- [ ] 16. Stop for review with the documents uncommitted and `spike/`
  untracked, and summarise.

Tasks, after approval:

- [ ] 17. On `swarm-spike`: commit the documents and the removal of this
  plan, leaving `spike/` untracked; `git push -u origin swarm-spike`; open
  the pull request and set it to merge by squash when its checks pass.
- [ ] 18. `git switch -c spike-swarm origin/main`, add `spike/` alone,
  commit, `git push -u origin spike-swarm`, then `git switch swarm-spike`.
  Open no pull request for `spike-swarm`. The working tree of
  `swarm-spike` must then be clean.
- [ ] 19. Watch the pull request's checks and report. Once it has merged,
  tidy the main checkout with `scripts/worktree clean`.

## Notes
