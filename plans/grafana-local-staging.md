# Grafana on local staging

## Goal

Grafana joins monitoring, on local staging only, as the first of two units.
It is reached through Caddy at `https://grafana.localhost:8443`, signs in
through the fake identity provider with one allowed email, and reads Loki as
its one data source. Local staging so rehearses everything the public unit
needs except a public hostname, its DNS record and a Google client. On every
other environment Grafana is defined and does not run.

The purpose of Grafana is to see what public staging does day to day and to
learn the stack. This unit makes no dashboard, no alert and no metric.

## Acceptance criteria

"Monitoring up" means `deploy/monitoring local up` has exited 0 beside a
running local staging. "The allowed email" is `admin@example.test`. "Signing
in to Grafana as X" means: `GET https://grafana.localhost:8443/login/generic_oauth`,
following its redirect to the fake provider, posting the provider's form
with the email X, and following the redirect back, all with one cookie jar.

### The fake identity provider (unit tests, `internal/fakeidp` and `cmd/fakeidp`)

1. A provider made with two clients completes a sign-in for each, with that
   client's id, secret and return address, and the identity token's `aud` is
   the id of the client that asked.
2. An authorization request with one client's id and the other client's
   return address is answered 400 and redirects nowhere.
3. A code issued to one client and redeemed with the other client's id and
   secret is answered 400 `invalid_grant`, and the code is spent: the first
   client's own, correct request with it is then answered `invalid_grant`
   too.
4. A token request with one client's id and the other's secret is answered
   401 `invalid_client`.
5. `fakeidp.New` with no client, or with two clients of the same id,
   returns an error.
6. An authorization request with no `nonce` completes a sign-in.
7. `cmd/fakeidp` with `-client <id>,<secret>,<return address>`, given once
   or several times, serves each such client beside the client of
   `-client-id`, `-client-secret` and `-redirect-url`. With no `-client` it
   serves that one client alone, as before.
8. `cmd/fakeidp` refuses, as it refuses any bad flag, a `-client` with fewer
   than three parts, one with an empty part, and one whose id is another
   client's, `-client-id`'s included.

### Grafana on local staging (`scripts/test e2e --monitoring`)

9. With monitoring up, the services `nommie-local-monitoring_loki`, `_alloy`
   and `_grafana` each show `1/1`, and
   `GET https://grafana.localhost:8443/api/health` answers 200 with
   `"database": "ok"`.
10. `deploy/monitoring local up` run again with nothing changed replaces no
    task of Grafana, as it replaces none of Loki and Alloy.
11. `up` run through the deployer's image, in the form `docs/monitoring.md`
    gives for `logs`, exits 0 and leaves Grafana at `1/1`.
12. After signing in to Grafana as the allowed email, `GET /api/user`
    answers 200 with that email, and `GET /api/user/orgs` shows the role
    `Admin`.
13. After signing in to Grafana as any other email, the same cookie jar gets
    401 from `GET /api/user`, and the list of users the allowed email's
    session reads at `GET /api/org/users` does not hold that email.
14. With no session, `GET /api/user` and `GET /api/search` answer 401.
    `GET /api/org` with basic auth `admin:admin` answers 401.
    `POST /login` with the JSON body `{"user":"admin","password":"admin"}`
    does not answer 200, and the cookie jar that sent it still gets 401 from
    `GET /api/user`.
15. In the allowed email's session, `GET /api/datasources/uid/loki` answers
    200 with type `loki`, URL `http://loki:3100`, `isDefault` true and
    `readOnly` true; `DELETE /api/datasources/uid/loki` is refused, and the
    data source is still there afterwards.
16. A call to the site's `/api/version` with a fresh trace id is found
    within 60 seconds through Grafana, in the allowed email's session, at
    `GET /api/datasources/proxy/uid/loki/loki/api/v1/query_range` with the
    query `{stack="nommie-local",service="backend"} |= "<trace id>"`.
17. A dashboard saved in the allowed email's session
    (`POST /api/dashboards/db`) is still returned by
    `GET /api/dashboards/uid/<uid>`, in a session made by signing in again,
    after `deploy/monitoring local down` and `up`.
18. Grafana's container runs as a user that is not root, with a read-only
    root filesystem, every capability dropped, no bind mount, a memory
    limit, and the `json-file` log driver with `max-size` 10m and `max-file`
    3. Its service publishes no port.
19. The networks of each container are exactly:
    - Grafana: `nommie-local-monitoring_loki` and `nommie-local-grafana`;
    - Loki: `nommie-local-monitoring_default` and
      `nommie-local-monitoring_loki`;
    - Alloy: `nommie-local-monitoring_default`;
    - Caddy and the fake provider: `nommie-local_default` and
      `nommie-local-grafana`;
    - Postgres and each backend: `nommie-local_default`.
20. With monitoring down, `GET https://localhost:8443/` and
    `GET https://localhost:8443/api/version` answer 200, and
    `GET https://grafana.localhost:8443/` answers 502.
21. With monitoring up, `GET https://grafana.localhost:8443/api/version`
    does not answer 200: the site's backends are not reached under
    Grafana's name.
22. A deploy of the site with monitoring running replaces no task of
    Grafana, as it replaces none of Loki and Alloy.
23. Monitoring starts with no site: `deploy/monitoring nosuchenv up`, for
    an environment whose site was never deployed, exits 0, makes the
    network `nommie-nosuchenv-grafana`, and leaves Loki and Alloy of
    `nommie-nosuchenv-monitoring` at `1/1` and Grafana at `0/0`.
    `deploy/monitoring nosuchenv down` then exits 0.
24. The site goes down and comes back under a running monitoring: with
    monitoring up, `scripts/staging down` exits 0 and removes the site's
    stacks, while Grafana stays at `1/1` with the same task and the network
    `nommie-local-grafana` remains. After `BACKEND_REPLICAS=2 scripts/staging up`,
    with no monitoring command run, `GET https://grafana.localhost:8443/api/health`
    answers 200 and Grafana's task is still the same.
25. Lines of Grafana reach Loki: the query
    `{stack="nommie-local-monitoring",service="grafana"}` returns lines.
26. After the sign-ins of criteria 12 and 13, no line of
    `{service="grafana"}` in Loki from the last 30 minutes holds the allowed
    email or the refused one.
27. `deploy/monitoring.yaml` rendered alone (`docker stack config`, as
    `scripts/check-environments` renders it for production) gives Grafana
    zero replicas, no secret, and no environment variable whose name begins
    `GF_AUTH_`.
28. `scripts/check-environments` exits 1 when `deploy/monitoring.local.yaml`
    does not render, and still exits 0 on the repository as it stands.

29. With monitoring down and the secret
    `nommie-local-monitoring_grafana_client_secret` removed,
    `deploy/monitoring local up` exits 0, the secret exists again, and
    signing in to Grafana as the allowed email works as in criterion 12.
30. With monitoring down and the site down, `scripts/staging reset` exits 0
    and leaves no network `nommie-local-grafana`;
    `BACKEND_REPLICAS=2 scripts/staging up` then exits 0, the network
    exists, and the site answers.

## Decisions

1. **The Grafana unit is done in two steps: local staging in this unit,
   public environments in the next.** The whole unit touches the site's
   Caddyfile, DNS and a new secret as well as monitoring, which is too much
   for one pull request. *Rejected:* everything in one unit; Grafana beside
   the development server (`just dev`), for which nothing is agreed.

2. **Grafana is reached through Caddy, on a name of its own,
   `https://grafana.localhost:8443` on local staging.** This is the route
   agreed for public environments, so local staging rehearses it, and the
   public unit adds only a hostname, DNS and the Google client. The site in
   the Caddyfile comes from a file for each kind of environment, imported as
   `dynamic-dns` is: `deploy/grafana-site.local` holds the site, and
   `deploy/grafana-site.public` holds a comment alone until the public unit.
   *Rejected:* Grafana publishing a port of its own on local staging, which
   leaves the Caddy route, the shared network and the root URL untried until
   Grafana faces the internet.

3. **ADR. The network Caddy and Grafana share belongs to neither stack.**
   It is a network of its own, `nommie-<environment>-grafana`, which both
   stacks name as external. `deploy/deploy` and `deploy/monitoring up` each
   make it when it is missing, so either stack is started, stopped and
   removed without the other, as before: the site goes down and comes back
   under a running Grafana, and monitoring starts where no site was ever
   deployed. Only Caddy and Grafana join it, and on local staging the fake
   provider. Grafana shares no network with Alloy: it reaches Loki on a
   network of monitoring's own, `nommie-<environment>-monitoring_loki`,
   that holds Grafana and Loki alone, so the piece that will face the
   internet is never one hop from the Docker socket. Accepted with it:
   - a site deploy gains a step that exists for Grafana's sake. It makes a
     network and nothing more: a deploy still never starts, waits for or
     checks monitoring, and monitoring still takes no deploy lock;
   - the network outlives both stacks. `scripts/staging reset` removes it
     when nothing uses it and leaves it otherwise; on a public environment
     nothing removes it.

   *Rejected:* the site's stack owning the network, under which
   `scripts/staging down` and `reset`, and so every end-to-end run, cannot
   finish while monitoring is up, and monitoring cannot start before the
   site; Grafana on the site's default network, which puts the piece facing
   the internet one hop from Postgres.

4. **Grafana signs in through the fake identity provider on local staging,
   with Grafana's generic OAuth.** The password form and basic auth are off
   in every environment, no first admin is created, and nobody is let in
   anonymously. One email is allowed, by a role rule that gives `Admin` to
   that email and nothing to any other, with the strict setting that refuses
   whoever gets no role. The allowed email on local staging is
   `admin@example.test`, the site's own admin there. Grafana's login name is
   the provider's subject, not the email, so that Grafana's log lines, which
   name the login, hold no email; criterion 26 checks it. *Rejected:*
   anonymous access as admin on local staging, which leaves every setting
   that guards the door untried until the public unit; a second fake
   provider service in monitoring's stack, which needs the site's image tag,
   a second published port and no less configuration.

5. **The fake provider serves several clients.** `fakeidp.New` takes one
   client or more. `cmd/fakeidp` keeps `-client-id`, `-client-secret` and
   `-redirect-url`, whose defaults development relies on, and gains
   `-client <id>,<secret>,<return address>`, which may be repeated. A code
   belongs to the client it was issued to. On local staging the provider
   joins the network of decision 3 under its alias `fakeidp.localhost`, so
   that Grafana reaches the token endpoint at the address the browser uses.
   *Rejected:* replacing the three flags by `-client` alone, which changes
   every caller for nothing.

6. **Grafana is a service of `deploy/monitoring.yaml` in every environment,
   with zero replicas unless the environment is `local`.** A stack cannot
   leave a service out, and the poller is held at zero replicas the same
   way. Everything that does not differ between environments is in
   `monitoring.yaml` and `deploy/grafana.ini`. What does differ is in a file
   of differences, `deploy/monitoring.local.yaml`: the root URL, every
   setting of the sign-in provider, and the secret. `deploy/monitoring` adds
   that file and sets one replica for `local` alone. *Rejected:* the whole
   service in `monitoring.local.yaml`, which the public unit would have to
   move.

7. **Grafana's client secret is a swarm secret of monitoring's,
   `nommie-<environment>-monitoring_grafana_client_secret`.** For `local`
   alone, `deploy/monitoring up` makes it when it is missing, with the
   throwaway value `grafana-local-secret`, which the fake provider takes in
   its `-client` flag. `scripts/staging` neither makes nor removes it: a
   secret that Grafana is using could not be removed by `reset`, which
   would tie the two stacks together again. Nothing removes it; it is
   removed by hand, as monitoring's volumes are. For any other environment
   `deploy/monitoring` makes no secret, and reads no stored value in any.
   Grafana reads the secret as a file, through
   `GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET__FILE`. *Rejected:*
   `scripts/staging up` making it beside the site's secrets.

8. **Grafana holds one data source, Loki, set from a file and not editable
   in the page.** Its uid is `loki`. Logs are read in Explore. Grafana's own
   database is on the volume `nommie-<environment>-monitoring_grafana-data`,
   which `down` keeps, so a dashboard made by hand survives. *Rejected for
   now:* dashboards kept as files in the repository, which wait until there
   is one worth keeping.

9. **The image is the stock `grafana/grafana:13.4.0`, pinned by version and
   updated by hand, as Loki's and Alloy's are.** Not a `-slim` tag, which
   lacks the bundled Loki plugin, and not `-distroless`, which has no shell:
   the entrypoint script reads the `__FILE` variable and the health check
   uses the image's `wget`. How an update to these images gets noticed stays
   an open point of the track, to be settled in the public unit.

10. **Grafana asks nothing of the internet.** Usage reporting, the checks
    for updates of Grafana and of plugins, the news feed, Gravatar, the
    plugin catalogue, the plugins preinstalled at start, external snapshots
    and public dashboards are all off.

## Affected

### Binding

**`internal/fakeidp`**
- `func New(issuer string, clients ...Client) (*Provider, error)`. An error
  with no client, or with two of one id.
- The authorization endpoint finds the client by `client_id` and requires
  that client's `RedirectURL`; it returns to that address.
- The token endpoint accepts the id and secret of any one client, in the
  Basic header or the form as now. A code is redeemed only by the client it
  was issued to, at that client's return address; anything else is
  `invalid_grant`, and the code is spent by the attempt, as now.
- The identity token's `aud` is the id of the client the code was issued
  to. The `WrongAudience` fault is unchanged.
- `SignInNext` is unchanged: it scripts the next authorization request,
  whichever client sends it.

**`cmd/fakeidp`**
- `-client <id>,<secret>,<return address>`, repeatable. The value is split
  at its first two commas. The three existing flags and their defaults do
  not change.

**The site's stack**
- `deploy/stack.yaml`: a network `grafana`, external, named
  `${STACK:?}-grafana`. Caddy joins `default` and `grafana`. A config `grafana-site`, named
  `${STACK:?}_grafana-site-${GRAFANA_SITE_HASH:?}`, from
  `./grafana-site.${DIFFERENCES:?}`, mounted in Caddy at
  `/etc/caddy/grafana-site`.
- `deploy/Caddyfile`: `import /etc/caddy/grafana-site` at the top level,
  outside the global options and outside the site's block. Nothing else in
  it changes.
- `deploy/grafana-site.local`: the site `https://grafana.localhost:8443`,
  which passes every request to `grafana:3000`.
- `deploy/grafana-site.public`: a comment alone, since Swarm refuses an
  empty config.
- `deploy/stack.local.yaml`: the fake provider gains the flag
  `-client grafana-local,grafana-local-secret,https://grafana.localhost:8443/login/generic_oauth`
  and joins `grafana` as well as `default`, with the alias
  `fakeidp.localhost` on both.
- `deploy/deploy` exports `GRAFANA_SITE_HASH`, made as `DYNAMIC_DNS_HASH`
  is, and makes the network `nommie-<environment>-grafana` when it is
  missing, before it first deploys the main stack: an overlay network of
  the swarm, not attachable. Being told the network already exists, as
  when `deploy/monitoring` made it in the same moment, is no failure. It
  does nothing else new: it never starts, waits for or checks monitoring.
- `scripts/check-environments` sets `GRAFANA_SITE_HASH`, and the hashes
  of monitoring's new configs, as it sets the others;
  `configs.grafana-site.file` joins the allowed differences. No other difference between the main stacks is
  allowed for this unit: the network and Caddy's place on it are the same
  on both sides. It needs no daemon, as now: an external network is not
  looked for when a stack is rendered.

**Monitoring's stack**
- `deploy/monitoring.yaml` gains the service `grafana`:
  - image `grafana/grafana:13.4.0`;
  - replicas `${GRAFANA_REPLICAS:-0}`;
  - networks `loki` (of this stack) and the external
    `${STACK:?}-grafana`, on which its alias is `grafana`;
  - the volume `grafana-data` at `/var/lib/grafana`;
  - read-only root filesystem, every capability dropped, a memory limit of
    512M, the stack's bounded `json-file` logging, a health check on
    `/api/health`, no published port, no bind mount.
- Loki joins `default` and `loki`. Alloy stays on `default` alone.
- `deploy/grafana.ini`, a config named after its contents as Loki's is,
  mounted at `/etc/grafana/grafana.ini`, holds what is the same everywhere:
  the password form off (`[auth] disable_login_form`), basic auth off,
  `[security] disable_initial_admin_creation`, `cookie_secure`, and the
  settings of decision 10. It names no sign-in provider and no address.
- `deploy/grafana-datasources.yaml`, a config likewise, mounted under
  `/etc/grafana/provisioning/datasources/`: Loki, uid `loki`, at
  `http://loki:3100`, the default, `editable: false`.
- `deploy/monitoring.local.yaml` adds to `grafana`: the root URL
  `https://grafana.localhost:8443/`; the generic OAuth provider, enabled,
  client id `grafana-local`, the fake provider's `/authorize` and `/token`
  at `http://fakeidp.localhost:8091`, scopes `openid email profile`, PKCE,
  automatic sign-in, the login name taken from `sub`, the role rule of
  decision 4 with the strict setting; and the external secret
  `${STACK:?}-monitoring_grafana_client_secret`.
- `deploy/monitoring`:
  - for `local`, deploys `monitoring.yaml` with `monitoring.local.yaml` and
    one Grafana replica; for any other environment, `monitoring.yaml` alone
    and none;
  - `up` makes the network `nommie-<environment>-grafana` when it is
    missing, as `deploy/deploy` does and with the same tolerance, and for
    `local` alone makes the secret of decision 7 when it is missing;
  - `down` leaves the network and the secret;
  - `up` waits for Grafana as it waits for Loki and Alloy, when Grafana has
    a replica;
  - `logs`, the arguments and the exit codes do not change. The header
    comment, which is also the usage text, is brought up to date where
    this unit makes it false: what `up` waits for, and the secret `up`
    makes for `local`.
- `scripts/check-environments` renders `monitoring.yaml` with
  `monitoring.local.yaml` as local, and fails when that does not render.
  The rendering of `monitoring.yaml` alone as production keeps its check.

**Local staging**
- `scripts/staging down` and `reset` work whether or not monitoring is up,
  and neither touches monitoring's stack, volumes or secret. `reset` also
  removes the network `nommie-local-grafana`, unless the stack
  `nommie-local-monitoring` exists, in which case it leaves the network
  and still exits 0. A removal that is tried and fails fails `reset`. `scripts/staging`
  changes in no other way.
- `scripts/test`: nothing but the time limit of the monitoring part, which
  goes from `-timeout 12m` to `-timeout 20m`; with it the `monitoring`
  job's `timeout-minutes` in `.github/workflows/ci.yml` goes from 20 to 30.
  Criteria 24 and 30 each take the site down and bring it back.

**The deployer's image** holds every new file of `deploy/` that
`deploy/deploy` and `deploy/monitoring` read.

**Must not change:** what the site serves at `https://localhost:8443`; the
backends' sign-in through the fake provider; `deploy/monitoring logs`; the
labels on lines in Loki; Alloy's configuration; that Loki and Alloy publish
no port and join no network of the site.

### Suggested shape

Read from the code and from Grafana's documentation at version 13.4.0; none
of it has been run.

`deploy/grafana-site.local`:

```
# Grafana, on a name of its own. Monitoring is optional: while it is not
# running, this site answers 502 and the main site is untouched.
https://grafana.localhost:8443 {
	# By the alias Grafana takes on the network it shares with Caddy.
	reverse_proxy grafana:3000
}
```

Caddy resolves an upstream's name when it dials, so it starts with no
Grafana there. It proxies WebSocket upgrades, which Grafana's live updates
use, with no further setting.

`deploy/stack.yaml`, the parts that change:

```yaml
  caddy:
    configs:
      - source: grafana-site
        target: /etc/caddy/grafana-site
    networks: [default, grafana]

networks:
  grafana:
    # Shared with Grafana alone, of monitoring's stack. It belongs to
    # neither stack: deploy/deploy and deploy/monitoring each make it when
    # it is missing, so that either stack is removed without the other.
    name: ${STACK:?}-grafana
    external: true
```

Caddy names `default` beside `grafana`: a service that lists its networks
joins those alone, and Caddy must stay on the site's. A service of another
stack joins an overlay network without `attachable`.

`deploy/monitoring.yaml`, the new service:

```yaml
  grafana:
    # Not a -slim tag, which lacks the Loki plugin, nor -distroless: the
    # entrypoint reads the __FILE variable and the health check needs wget.
    image: grafana/grafana:13.4.0
    configs:
      - source: grafana
        target: /etc/grafana/grafana.ini
      - source: grafana-datasources
        target: /etc/grafana/provisioning/datasources/loki.yaml
    volumes:
      - grafana-data:/var/lib/grafana
      # The Loki plugin is a process of its own and makes its socket here.
      - type: tmpfs
        target: /tmp
    networks:
      loki:
      grafana:
        aliases: [grafana]
    read_only: true
    cap_drop: [ALL]
    healthcheck:
      test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:3000/api/health"]
      interval: 5s
      timeout: 3s
      retries: 5
      start_period: 60s
      start_interval: 1s
    deploy:
      replicas: ${GRAFANA_REPLICAS:-0}
      resources:
        limits:
          memory: 512M
    logging: *logging

networks:
  loki:
  grafana:
    name: ${STACK:?}-grafana
    external: true
```

Making the network, in both scripts:

```bash
docker network inspect "$STACK-grafana" >/dev/null 2>&1 ||
  docker network create --driver overlay "$STACK-grafana" >/dev/null 2>&1 ||
  docker network inspect "$STACK-grafana" >/dev/null
```

`deploy/grafana.ini`:

```ini
[server]
http_port = 3000

[security]
cookie_secure = true
disable_initial_admin_creation = true
disable_gravatar = true

[auth]
disable_login_form = true

[auth.basic]
enabled = false

[analytics]
reporting_enabled = false
check_for_updates = false
check_for_plugin_updates = false
feedback_links_enabled = false

[news]
news_feed_enabled = false

[plugins]
plugin_admin_enabled = false
preinstall_disabled = true
public_key_retrieval_disabled = true

[snapshots]
external_enabled = false

[public_dashboards]
enabled = false
```

`deploy/grafana-datasources.yaml`:

```yaml
apiVersion: 1
datasources:
  - name: Loki
    type: loki
    uid: loki
    access: proxy
    url: http://loki:3100
    isDefault: true
    editable: false
```

`deploy/monitoring.local.yaml`:

```yaml
services:
  grafana:
    environment:
      GF_SERVER_ROOT_URL: https://grafana.localhost:8443/
      GF_AUTH_GENERIC_OAUTH_ENABLED: "true"
      GF_AUTH_GENERIC_OAUTH_NAME: the fake provider
      GF_AUTH_GENERIC_OAUTH_CLIENT_ID: grafana-local
      GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET__FILE: /run/secrets/grafana_client_secret
      GF_AUTH_GENERIC_OAUTH_SCOPES: openid email profile
      GF_AUTH_GENERIC_OAUTH_AUTH_URL: http://fakeidp.localhost:8091/authorize
      GF_AUTH_GENERIC_OAUTH_TOKEN_URL: http://fakeidp.localhost:8091/token
      GF_AUTH_GENERIC_OAUTH_USE_PKCE: "true"
      GF_AUTH_GENERIC_OAUTH_AUTO_LOGIN: "true"
      GF_AUTH_GENERIC_OAUTH_ALLOW_SIGN_UP: "true"
      GF_AUTH_GENERIC_OAUTH_LOGIN_ATTRIBUTE_PATH: sub
      GF_AUTH_GENERIC_OAUTH_ROLE_ATTRIBUTE_PATH: email == 'admin@example.test' && 'Admin'
      GF_AUTH_GENERIC_OAUTH_ROLE_ATTRIBUTE_STRICT: "true"
    secrets:
      - grafana_client_secret

secrets:
  grafana_client_secret:
    name: ${STACK:?}-monitoring_grafana_client_secret
    external: true
```

`allow_sign_up` stays on so that the allowed email's account is made at its
first sign-in; the strict role rule is what keeps everyone else out. No
user-info address is set: Grafana takes the email from the identity token.

Other places that change:
- `deploy/Dockerfile.deployer.dockerignore`: `!deploy/grafana-site.*`,
  `!deploy/monitoring.*.yaml`, `!deploy/grafana.ini`,
  `!deploy/grafana-datasources.yaml`.
- `internal/deployscripts/fakedocker_test.go` and
  `internal/deployscripts/publicversion_test.go` write the files a deploy
  reads into a temporary folder (`Caddyfile`, `dynamic-dns.local`,
  `dynamic-dns.public`); they need `grafana-site.local` and
  `grafana-site.public` there too, and the fake `docker` of those tests
  must answer the network commands `deploy/deploy` now runs. These are
  fixtures, for the implementation session.
- `internal/stagingcheck/monitoringhelpers_test.go`: `TestMain` removes the
  volume `grafana-data` too, and leaves the network `nommie-local-grafana`,
  which the running site is on, and the secret, which is throwaway and kept
  as `scripts/staging down` keeps the site's. The test of criterion 23
  removes what it made when it ends: the volumes of
  `nommie-nosuchenv-monitoring` and the network `nommie-nosuchenv-grafana`; `monitoringSnapshot` takes in Grafana's tasks;
  a helper that signs in to Grafana, modelled on `signIn` in
  `helpers_test.go`. Helpers are the implementation session's.
- Existing tests named to the test engineer, to take in Grafana beside Loki
  and Alloy: `TestMonitoringUpDeploysTheStack`,
  `TestMonitoringDownKeepsTheVolumes`,
  `TestMonitoringSiteDeployReplacesNoMonitoringTask`,
  `TestMonitoringHasMemoryLimitsAndBoundedLogs`,
  `TestMonitoringEveryServiceHasLines`, and the tests of
  `cmd/fakeidp/main_test.go`. New tests are named `TestMonitoring…` and sit
  behind the tags `staging && monitoring`.
  `TestMonitoringPublishesNoPortAndJoinsNoSiteNetwork` stays as it is, for
  Loki and Alloy alone: Grafana's ports and networks are new tests, of
  criteria 18 and 19.
- `internal/stagingcheck/pollerstack_test.go` renders `stack.yaml` with a
  fixed set of variables and needs `GRAFANA_SITE_HASH` among them: a
  fixture, for the implementation session.
- `.github/dependabot.yml`: Grafana joins the comment's list of what is
  updated by hand.
- `UP_TIMEOUT` in `deploy/monitoring` becomes 180 seconds: Grafana's first
  start, on a new volume, sets up its database.

Facts taken from documentation or source and not run here. Where one proves
false and the criteria cannot be met as the plan stands, that is a decision
to raise:
- Grafana runs with a read-only root filesystem given a writable
  `/var/lib/grafana` and a tmpfs at `/tmp`. One report of a database error
  in that arrangement is still open upstream.
- For an email other than the allowed one, the role rule yields no role and
  the strict setting refuses the sign-in without making a user.
- Grafana sends no `nonce`, uses PKCE with S256, and offers the client
  secret in a Basic header first, all of which the fake provider accepts.
- With the login name taken from `sub`, Grafana's log lines hold no email,
  on a sign-in that succeeds and on one that is refused.
- A provisioned data source with `editable: false` refuses deletion through
  the API.
- Swarm accepts a tmpfs mount written in the long form in a stack file.
  `docker stack deploy` ignores an option it does not support with only a
  warning, so confirm the hardening with `docker inspect`.

Documents:
- `docs/monitoring.md`: Grafana, how it is reached and signed in to on
  local staging, the networks and who makes the shared one, the secret and
  how to remove it, who runs as root, the new volume, updating the image.
- `docs/staging.md`: the files, what Caddy serves, signing in on local
  staging (the provider's second client), the network a deploy makes and
  `reset` removes.
- `docs/sign-in.md`: the fake provider's `-client` flag, where its flags
  are described.
- `docs/testing.md`, if what `--monitoring` covers is described there in a
  way this changes.
- `docs/setup/monitoring-stream.md`: the public unit as what comes next,
  with what this unit leaves it (the Google client and whether it uses
  Grafana's Google provider or the generic one, the hostname, its DNS
  record and certificate, the allowed email as a stored value, the role
  rule, the image-update open point); the measurements below.
  `docs/setup/handover-to-claude-code.md`: the track's status line.
  `docs/setup/test-speed.md`: the `monitoring` job's new time.

## Open questions

None.

## Tasks

- [ ] `internal/fakeidp`: several clients; `cmd/fakeidp`: the `-client`
      flag. Tests of criteria 1 to 8 from the test engineer.
- [ ] The site's stack: the network, Caddy on it, the `grafana-site`
      config and its two files, the Caddyfile's import, the hash in
      `deploy/deploy`, the fake provider's flag and network on local
      staging, the fixtures of `internal/deployscripts`.
- [ ] `scripts/staging reset`: the network.
- [ ] Monitoring's stack: the Grafana service, the `loki` network,
      `grafana.ini`, the data source file, `monitoring.local.yaml`, and
      `deploy/monitoring`'s files, replicas, checks and wait.
- [ ] `scripts/check-environments` and the deployer image's ignore file.
- [ ] Helpers in `internal/stagingcheck`; tests of criteria 9 to 30 from
      the test engineer, with the existing tests named above.
- [ ] Confirm each unrun fact listed under "Suggested shape", and raise any
      that fails.
- [ ] Measure on local staging and record in
      `docs/setup/monitoring-stream.md`: Grafana's peak and idle memory
      over a run of `scripts/test e2e --monitoring`, and that run's time.
- [ ] The documents listed above, and the comment in
      `.github/dependabot.yml`.
- [ ] The record in `docs/adr/` for decision 3.
- [ ] `scripts/test`, `scripts/test e2e` and `scripts/test e2e --monitoring`.
- [ ] The `code-reviewer` subagent, then `scripts/generate` twice,
      `scripts/vuln`.

## Notes
