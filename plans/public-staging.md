# Public staging

## Goal

Put the whole site on the internet from the development machine, under a
real name on port 443, with a Let's Encrypt certificate and Google sign-in.
It is a second Swarm stack, `nommie-staging`, beside local staging
(`nommie-local`), deployed by `deploy/deploy staging`.

The unit also makes the environments alike, so that what is checked on
local staging is what runs in public:

- every environment runs one custom Caddy image from one Caddyfile;
- every credential is read from a file, in a stack from Swarm's secret
  store;
- the backend connects to Postgres as a restricted role;
- public staging and production share one file of differences,
  `deploy/stack.public.yaml`. Production will add only a file of values.

Production itself is not part of this unit.

## Acceptance criteria

"The example values" are those of `deploy/public.env.example`. "Rendering"
is `docker stack config`, which needs no daemon and no swarm.

### The server's settings (unit tests, `internal/config`)

1. With `DATABASE_URL=postgres://app@host:5432/db` and
   `DATABASE_PASSWORD_FILE` naming a file that holds `p@ss/word` and a
   newline, `config.Load` succeeds, and parsing its `DatabaseURL` gives the
   user `app`, the password `p@ss/word` and the same host, port, database
   and query parameters.
2. `GOOGLE_CLIENT_SECRET_FILE` naming a file gives `ClientSecret` the
   file's contents. Line breaks at the end of a credential file are
   removed, however many; nothing else is.
3. A credential file that is missing, unreadable, empty, or holds only
   white space is refused, as is a `_FILE` variable that is unset. The error
   names the variable, and holds neither the variable's value nor the
   file's contents. Several faults are all reported at once, as today.
4. `DATABASE_URL` is refused, naming the variable and repeating none of its
   value, when it holds a password, before the `@` or as a `password` query
   parameter, or when it names no user.
5. `GOOGLE_CLIENT_SECRET` is not read: with it set and
   `GOOGLE_CLIENT_SECRET_FILE` unset, `config.Load` fails and names
   `GOOGLE_CLIENT_SECRET_FILE`.
6. `config.LoadMigration` reads `DATABASE_URL`, `DATABASE_PASSWORD_FILE`,
   `DATABASE_OWNER` and `DATABASE_OWNER_PASSWORD_FILE` by the same rules. It
   gives a URL for the owner, with the server, database and query
   parameters of `DATABASE_URL`, and the name and password of the
   restricted role. It is refused when `DATABASE_OWNER` is unset, and when
   it names the same role as `DATABASE_URL`.

### The two roles (integration tests, `internal/storage/migrations`)

"The migration step" here is `migrations.Apply` and then
`migrations.GrantRole`, as `cmd/migrate` calls them. A role belongs to the
whole server, which every checkout's test runs share. So these tests never
name `nommie_app`: each uses a role with a random name beginning
`nommie_test_role_`, and removes it when it ends, with `DROP OWNED BY` in
each database it was granted rights in and then `DROP ROLE`.

7. After the migration step, the role it was given exists, can log in with
   its password, is not a superuser, and cannot create databases or roles.
8. Connected as that role, rows of a table of the game can be read,
   inserted, changed and deleted, and `goose_db_version` can be read.
   Creating, altering, dropping and truncating a table, and writing to
   `goose_db_version`, are each refused for want of permission.
9. Running the step again with a new password changes the password: the new
   one logs in and the old one does not.
10. Four runs of the step at once, against four different databases of one
    server, all succeed.
11. The existing integration tests pass with the code under test connected
    as the restricted role. A test uses the owner's connection only for a
    statement of its own that changes the schema, a trigger included, or
    writes to `goose_db_version`.

### The stacks (the check, `scripts/check-environments`, run by `scripts/lint`)

It renders two things for each side: the main stack (`stack.yaml` with
`stack.local.yaml` or `stack.public.yaml`) and the migration stack
(`migrate.yaml`, with `migrate.local.yaml` for local staging). The publish
stack has no file that differs.

12. It passes on the finished tree, with no swarm active and no Docker
    daemon running.
13. It fails, and prints the setting's path and both values, when a
    difference between local staging and the public file is not on its list
    of allowed ones. Show it by hand with three faults, undone after:
    `stop_grace_period: 5s` on the backend in `deploy/stack.local.yaml`; a
    new variable on the backend in `deploy/stack.public.yaml`; a different
    Postgres image in `deploy/stack.public.yaml`.
14. It fails when the main, migration or publish stack, rendered for the
    public side as the stack `nommie-production` with the example values,
    holds the word `staging` in any setting. The checkout's own path, which
    the rendering writes before the name of a config's file, does not count.
    Show it by hand by writing the word into `deploy/stack.public.yaml`.
15. It fails when the public file renders without one of the example's
    values set, that is, when a value has a fallback. Show it by hand.
16. It adds less than two seconds to `scripts/lint`.

### Local staging (the staging check, `scripts/test e2e`)

17. All existing tests of `scripts/test e2e` pass, changed only where this
    plan says.
18. `docker inspect` of the containers of the backend, Postgres, Caddy and
    the migration job shows none of the four credentials' values.
19. Caddy's container runs as a user other than root, from an image named
    `nommie-caddy`, and `caddy list-modules` in it lists
    `dns.providers.cloudflare` and `dynamic_dns`.
20. The page's response carries no `Alt-Svc` header.
21. The backends' sessions in Postgres are those of `nommie_app`.
22. Deploying again with a new `IMAGE_TAG` and no change to Caddy's files
    leaves Caddy's task as it was.
23. A deploy of a public environment with secrets missing stops before any
    step runs, exits non-zero and names every missing secret, and none that
    exists.
24. A deploy of a public environment with no file of values, and with one
    that lacks a value, stops before any step runs, exits non-zero and names
    the file or the variable.

The tests of 23 and 24 run the script from a temporary copy of `deploy/`,
as the test of a broken Caddyfile does, for an environment named `check`,
with a `check.env` made from the example. So they touch neither a real file
of values nor a secret in use. None of `check`'s secrets exists at first;
the test creates one of the four and sees the other three named. "Before
any step runs" is shown by there being no network `nommie-check_default`
and no stack whose name begins `nommie-check`. The copy leaves out every
`.env` file, so that real values are never copied.

### Public staging (by hand, recorded in Notes without the site's name)

25. From a device outside the home network, the site opens at its https
    address with a certificate the browser trusts.
26. An allowed email signs in through Google and plays a move; the table
    updates without a reload.
27. An email not on the list is turned away with the `restricted` message,
    and no account is made.
28. `ADMIN_EMAIL`'s account has the admin pages.
29. After the DNS record is set by hand to `192.0.2.1` and Caddy's task is
    restarted, the plugin sets the record back to the connection's address.
30. Local staging and `just dev` both still work while it runs.

### CI

31. The `staging` job takes no more than ten seconds longer than before,
    once Caddy's image is in its cache; the figures go in Notes.

## Decisions

### The file of differences

1. **`deploy/stack.public.yaml`, for public staging and production.** It is
   named for what the two have in common, a public address. Rejected:
   `stack.staging.yaml`, which production would have to rename or copy; a
   file each, which drift apart.
2. **Values are in `deploy/<environment>.env`, ignored by git. (ADR)** The
   repository is public; the site's name resolves to a home connection and
   the emails are personal data. The committed `deploy/public.env.example`
   lists every value with made-up ones, and is what the check renders. The
   cost is that real values have no history, so a copy is kept in the
   password manager with the credentials. Rejected: committing the name
   alone, which publishes the link and needs two files for each
   environment; putting the emails in the secret store, where adding a
   player means replacing a secret.
3. **`deploy/deploy` finds the files by one rule:** `local` uses
   `stack.local.yaml` and no values; any other name uses
   `stack.public.yaml` with `<name>.env`, and is refused without that file.
   So production starts with `deploy/production.env` and no change to a
   committed file.
4. **The values have names of their own,** beginning `SITE_`. `just` loads
   `.env` into every recipe, so a name that development sets, such as
   `GOOGLE_CLIENT_ID`, could reach a stack when the values file lacks it.
5. **Every value must be set.** `SITE_ALLOWED_EMAILS` alone may be empty,
   and must still be written: empty opens sign-up to everyone, so it has to
   be chosen. Public staging names its players.

### Step 9's items: which come now

The test was whether leaving an item for step 9 would mean changing
`stack.public.yaml` or `stack.yaml` then.

| Item | Now? | Why |
|---|---|---|
| The two database roles | **Yes** | They change which secrets exist, what each container receives and the server's database URL, in every environment. Later, a live database would have to be moved to them |
| Port 80, for the redirect to https | **Yes** | It is a line in the shared file. On public staging the router need not forward it |
| The commit in the server, and its endpoint | No | Made in the image's build; the path is served by the Caddyfile all environments share |
| Removing a replaced build's files after thirty days | No | Inside the publish step's image and `publish.yaml`, which name no environment |
| Deploying a named version tag | No | A command that checks out a tag, then runs the build and `deploy/deploy` as they are |
| The reversed order of a rollback | No | Inside `deploy/deploy` |
| Backups | No | A stack of its own, as every optional part is, so that a fault in it stops no deploy. It joins the network `<stack>_default` and reads its secrets by fixed names, and both exist after this unit |
| A command that shows production's logs | No | Reads the stack; changes nothing |

**The test of the plan:** production needs `deploy/production.env`, its four
secrets and nothing else from these files. Criteria 14 and 15 show that the
shared file holds nothing of staging's and that every value comes from the
values file. One thing could still break this, and cannot be learnt on the
development machine, where Docker Desktop hides callers' addresses: if
ports in host mode do not show callers' addresses on the production host,
Caddy runs outside Swarm there. That check stays the first of step 9.

### Credentials

6. **The server and the migration step read a credential only from the file
   its `_FILE` variable names, in every environment, development and tests
   included. (ADR)** With no fallback there is one path, and it is the one
   production uses. In a stack the files are Swarm secrets, so
   `docker inspect` shows none. Rejected: accepting either form, which
   leaves production's path untested in development.
7. **The password leaves `DATABASE_URL`.** One secret then serves both
   sides, and `scripts/dev-env` goes on rewriting a URL that is no secret.
   Rejected: the whole URL as a secret, which holds the password a second
   time, so the two could disagree.
8. **Four secrets, declared `external` in the shared files,** each named
   `<stack>_<name>`: `database_owner_password`, `database_password`,
   `google_client_secret` and `cloudflare_api_token`. Nothing in the
   checkout holds one. To replace one, the stacks are removed, the secret is
   made again and the site deployed: under a minute down. The exception is
   the owner's password, which Postgres takes only when its volume is new.
9. **`scripts/staging up` creates local staging's secrets when they are
   missing,** with fixed throwaway values. `down` keeps them, since the
   data it keeps was made with them; `reset` removes them. The fake
   provider goes on taking the client secret as a flag.
10. **Development's and the tests' credentials are committed files in
    `deploy/dev-secrets/`.** They are throwaway, for a server that listens
    on this machine alone, and two of the three are already published in
    `.env.example` and `deploy/compose.dev.yaml`. "Binding" gives them.

### The two database roles

11. **`nommie` owns the schema and only the migration step connects as it;
    the backend connects as `nommie_app`, which can read and write rows and
    nothing else. (ADR)** `nommie` stays the superuser that the Postgres
    image creates; only Postgres and the migration step receive its
    password. Rejected: a third role between them, which protects nothing
    further, because the migration step creates roles.
12. **The migration step creates the restricted role, sets its password and
    grants its rights, on every run.** New tables are then covered, a new
    password takes effect with a deploy, and test databases are covered by
    the same code. Rejected: a script run by the Postgres image, which runs
    only on a new volume; the schema file, because a role belongs to the
    server and not to one database; default privileges, which do not cover
    tables that exist already.
13. **The role's name and password come from the backend's own settings,**
    `DATABASE_URL` and `DATABASE_PASSWORD_FILE`. The step adds only
    `DATABASE_OWNER` and `DATABASE_OWNER_PASSWORD_FILE`, so the server, the
    database and the role are each written once.
14. **Integration tests run the code as the restricted role.** Otherwise a
    query that needs more rights would pass every test and fail on staging.

### Caddy

15. **One image, `nommie-caddy`, tagged with the first twelve characters of
    the SHA-256 of `deploy/Dockerfile.caddy`.** Tagged with the commit, every
    deploy would replace Caddy and drop every connection. The file pins
    every version it uses, so the tag changes exactly when the image should.
16. **Caddy runs as a non-root user,** 65532, like the other images.
17. **The token is read by Caddy's `{file.…}` placeholder.** Local staging
    has a dummy token, because the plugin does not start without one that is
    well formed.
18. **The `dynamic_dns` block is in `deploy/dynamic-dns.public`,** imported
    inside the Caddyfile's global options. `deploy/dynamic-dns.local` holds a
    comment, because Swarm refuses an empty config.
19. **HTTP/1.1 and HTTP/2 only.** Caddy otherwise advertises HTTP/3, on a
    UDP port that no stack publishes and no test has used.

### Deploying

20. **Public staging runs images of a clean commit, with no version tag.**
    `scripts/build-images` refuses uncommitted work, so what runs can be
    named. Version tags arrive with the first release. The one exception is
    the trial before review (Tasks).
21. **`deploy/deploy` checks before it changes anything:** it renders every
    stack and looks for every secret. Otherwise a fault in a value would
    show only after the migration had run.
22. **The last step asks the site on this machine's own address,** with the
    site's name and, except on `localhost`, its certificate checked. Many
    home routers do not pass a request for their own outside address back
    in. Being reachable from outside is checked by hand.
23. **The site has 180 seconds to answer, not thirty.** On a first deploy
    Caddy waits for the DNS challenge. A site that answers sooner ends the
    wait at once.

### The check

24. **A shell script run by `scripts/lint`,** so by CI's `lint` job. It
    flattens the two rendered stacks to lines of `path = value` and compares
    them. Rejected: a Go test, which needs a YAML library and whose saved
    pass would not notice a change to a file that Docker read; a job of its
    own, whose start-up costs more than the check.

### Accepted

- Docker Desktop hides callers' addresses, so every outside caller to
  public staging shares one count: 300 calls and then 50 a second, and ten
  sign-in requests and then one every six seconds. A sign-in makes two, so
  about five people can sign in at once.
- Public staging is down while the development machine is off or asleep.
- `caddy-dynamicdns` has no releases and is pinned to a commit. If it proves
  unreliable, the record is updated by a program outside Caddy.
- `scripts/vuln` does not cover the Caddy image. Its versions are updated by
  hand, as Postgres' is.

## Affected

### Binding

**Files in `deploy/`**

| File | Change |
|---|---|
| `stack.public.yaml` | New: the backend's `PUBLIC_URL`, `OIDC_ISSUER_URL`, `GOOGLE_CLIENT_ID`, `ALLOWED_EMAILS` and `ADMIN_EMAIL`; Caddy's `SITE_ADDRESS`, `DNS_ZONE` and `DNS_LABEL`; ports 80 and 443 over TCP in host mode. Nothing else |
| `public.env.example` | New: `SITE_HOST`, `SITE_DNS_ZONE`, `SITE_DNS_LABEL` (`@` for the zone itself), `SITE_CLIENT_ID`, `SITE_ADMIN_EMAIL`, `SITE_ALLOWED_EMAILS` |
| `stack.yaml` | Gains what all environments share: the secrets, the database's names and URL, the custom Caddy and its second config |
| `stack.local.yaml` | Keeps only local staging's address, provider settings, port and `fakeidp` |
| `migrate.yaml` | Gains the step's settings and its two secrets |
| `migrate.local.yaml` | Keeps only the `MIGRATE_DATABASE_URL` override, which the staging check uses |
| `Dockerfile.caddy`, its `.dockerignore`, `dynamic-dns.local`, `dynamic-dns.public`, `dev-secrets/` | New |
| `Caddyfile`, `images.hcl`, `deploy` | Changed as decided above |

`.gitignore` gains `/deploy/*.env`. `deploy/compose.dev.yaml` does not
change.

**Development's credentials**

| File in `deploy/dev-secrets/` | Holds |
|---|---|
| `database_owner_password` | `nommie`, as `deploy/compose.dev.yaml` sets |
| `database_password` | `nommie-app` |
| `google_client_secret` | `nommie-dev-secret`, the fake provider's default |

`.env.example` loses `GOOGLE_CLIENT_SECRET` and holds:

```
DATABASE_URL=postgres://nommie_app@localhost:5432/nommie
DATABASE_PASSWORD_FILE=deploy/dev-secrets/database_password
DATABASE_OWNER=nommie
DATABASE_OWNER_PASSWORD_FILE=deploy/dev-secrets/database_owner_password
GOOGLE_CLIENT_SECRET_FILE=deploy/dev-secrets/google_client_secret
```

The paths are relative to the repository's root, where `just` and
`scripts/test` run the programs. Go's tests receive complete URLs and read
none of these files.

**Local staging's secrets:** the owner's password is `nommie-local` and the
client secret `nommie-local-secret`, as now; the restricted role's password
is `nommie-local-app`; the Cloudflare token is forty letters `a`.

**Go interfaces**

```go
// package config
type Migration struct {
	OwnerURL     string // complete, with the owner's password: never log it
	Role         string // the restricted role, from DATABASE_URL
	RolePassword string // never log it
}
func LoadMigration() (Migration, error)

// package migrations: creates the role if it is missing, sets its password
// and grants its rights in the database db is connected to, as the owner.
func GrantRole(ctx context.Context, db *sql.DB, role, password string) error

// package testdb: a pool for the owner on the same database as pool, which
// came from New. It closes before that database is dropped.
func Owner(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool
```

**Settings of the programs**

| Variable | Server | Migration step |
|---|---|---|
| `DATABASE_URL`: the restricted role, no password | yes | yes |
| `DATABASE_PASSWORD_FILE` | yes | yes |
| `DATABASE_OWNER`, `DATABASE_OWNER_PASSWORD_FILE` | never | yes |
| `GOOGLE_CLIENT_SECRET_FILE`, in place of `GOOGLE_CLIENT_SECRET` | yes | no |

- `config.Config` keeps its fields: `DatabaseURL` is still complete, with
  the password, and nothing that uses it changes.
- Only `internal/config` reads the environment. `cmd/migrate` stops doing
  so itself.

**Commands**

- `IMAGE_TAG=<tag> deploy/deploy staging` deploys public staging. The order
  of a deploy does not change.
- `scripts/build-images` still prints the commit's tag alone as its last
  line, and builds Caddy's image only when that tag is not on the machine.
- `scripts/check-environments` takes no arguments, exits 0 or 1, and is run
  by `scripts/lint`.

**Must not change:** the API, the schema file, the front end, the names of
local staging's stacks, its address, and the order and limits of the steps
of a deploy apart from decision 23.

### Suggested shape

Tried on 2026-12-16 in throwaway copies: the Caddy build, its start with a
dummy token, `import` in the global block, the non-root user under Swarm
with a secret, the layered stack files, the flattening script and the SQL
below. The Go code and the edits to the scripts are untried.

**`deploy/Dockerfile.caddy`** (about 50 seconds to build from nothing):

```
FROM caddy:2.11.9-builder AS build
RUN xcaddy build v2.11.9 \
    --with github.com/caddy-dns/cloudflare@v0.2.4 \
    --with github.com/mholt/caddy-dynamicdns@67d107a42c02

FROM caddy:2.11.9
COPY --from=build /usr/bin/caddy /usr/bin/caddy
RUN mkdir -p /data/caddy /config/caddy && chown -R 65532:65532 /data /config
USER 65532:65532
```

It was built without the two `@` versions, which are the ones that build
resolved to. `COPY` keeps the capability that lets a non-root user bind
port 443. The image copies nothing from the repository, so its
`.dockerignore` is `*`.

**`deploy/Caddyfile`**, the global block:

```
{
	admin off
	servers {
		protocols h1 h2
	}
	acme_dns cloudflare {file./run/secrets/cloudflare_api_token}
	import /etc/caddy/dynamic-dns
}
```

**`deploy/dynamic-dns.public`:**

```
dynamic_dns {
	provider cloudflare {file./run/secrets/cloudflare_api_token}
	domains {
		{$DNS_ZONE} {$DNS_LABEL}
	}
	versions ipv4
}
```

**`deploy/stack.yaml`:** the config `dynamic-dns` has the file
`./dynamic-dns.${DIFFERENCES:?}` and the name
`${STACK:?}_dynamic-dns-${DYNAMIC_DNS_HASH:?}`, as `caddyfile` has now. Each
secret has `external: true` and the name `${STACK:?}_<name>`. Postgres takes
`POSTGRES_PASSWORD_FILE`. Caddy's image is `nommie-caddy:${CADDY_TAG:?}`.

**`deploy/deploy`:**

- `case` on the environment's name sets `DIFFERENCES` to `local` or
  `public`; for `public`, the values file is sourced under `set -a`.
- `CADDY_TAG` and `DYNAMIC_DNS_HASH` are made as `CADDYFILE_HASH` is.
  `scripts/build-images` makes `CADDY_TAG` the same way.
- The checks render the main stack and both job stacks. The names of the
  secrets come from the rendered files:
  `sed -n '/^secrets:/,/^[a-z]/s/^ *name: //p'`.
- `check_site` passes curl `--connect-to '::127.0.0.1:'`, which keeps the
  port and the name and changes only the address.

**The migration step,** after `migrations.Apply`, as the owner in one
transaction:

```sql
SET LOCAL log_min_error_statement = panic;
LOCK TABLE pg_authid IN SHARE ROW EXCLUSIVE MODE;
-- CREATE ROLE, if pg_roles does not have it
ALTER ROLE … LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD …;
GRANT USAGE ON SCHEMA public TO …;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO …;
REVOKE INSERT, UPDATE, DELETE ON goose_db_version FROM …;
```

- The first line keeps the password out of Postgres' log if a statement
  fails. The lock is there because a role belongs to the whole server and
  test runs overlap; an advisory lock covers one database only.
- These statements take no parameters. Let Postgres quote the name and the
  password, with `SELECT format('… %I … %L', $1, $2)`, and run the result.
- The code fits in `internal/storage/migrations`, called by `cmd/migrate`.

**Tests' databases:** `scripts/test` exports an owner's URL beside
`TEST_DATABASE_URL`, which becomes the restricted role's. `testdb.Tx` and
`testdb.New` connect as the restricted role, and clone and drop as the
owner. `testdb.Owner` serves the six files whose tests need the owner, which
Tasks names; in each, only the statement that needs it moves to that pool.
`storagetest.BuildFixture` grants `PUBLIC`
the right to read its `fixture` schema. A clone keeps the template's grants.

**`scripts/check-environments`:** render local and public with the same
`STACK`, `IMAGE_TAG` and hashes, flatten each, sort, `diff`, and drop the
lines whose path is allowed. This awk program worked on both:

```awk
{ match($0, /^ */); ind = RLENGTH; body = substr($0, ind + 1)
  while (n > 0 && (depth[n] > ind || (depth[n] == ind && !(body ~ /^- / && !item[n])))) n--
  while (body ~ /^- /) { n++; depth[n] = ind; key[n] = "-"; item[n] = 1; body = substr(body, 3); ind += 2 }
  if (match(body, /^[A-Za-z0-9_.\/-]+:( |$)/)) {
    k = substr(body, 1, RLENGTH); sub(/: ?$/, "", k); v = substr(body, RLENGTH + 1)
    n++; depth[n] = ind; key[n] = k; item[n] = 0
  } else v = body
  if (v != "") { p = ""; for (i = 1; i <= n; i++) p = p (i > 1 ? "." : "") key[i]; print p " = " v } }
```

The checkout's path is removed from both sides first. The migration stacks
may not differ at all while `MIGRATE_DATABASE_URL` is unset, as the script
leaves it. In the main stack the allowed paths are `configs.dynamic-dns.file`; under
`services.backend.environment`, the five variables of `stack.public.yaml`;
under `services.caddy.environment`, `SITE_ADDRESS`, `DNS_ZONE` and
`DNS_LABEL`; everything under `services.caddy.ports`; and everything under
`services.fakeidp`.

**CI's `staging` job:** `actions/cache`, at the commit the workflow already
pins, keeps a `docker save` of Caddy's image, keyed by
`hashFiles('deploy/Dockerfile.caddy')`. A hit is loaded before
`scripts/build-images`; after a miss the image is saved.

## Open questions

None. The site's name and the other values are not needed to build the
unit: they go into `deploy/staging.env` on the machine, and never into the
repository, this plan or the pull request.

## Tasks

Build:

- [ ] `internal/config`: the credential files and `LoadMigration`; then
      `cmd/migrate`
- [ ] The restricted role in the migration step
- [ ] `deploy/dev-secrets/`, `.env.example`, `scripts/test`,
      `internal/testdb`, `BuildFixture`
- [ ] Caddy's image, `images.hcl`, `scripts/build-images`, the Caddyfile and
      the two `dynamic-dns` files
- [ ] The stack and migration files, `public.env.example`, `.gitignore`
- [ ] `deploy/deploy`
- [ ] `scripts/staging`: the secrets
- [ ] `scripts/check-environments`, called by `scripts/lint`
- [ ] CI: the cache of Caddy's image
- [ ] `.github/dependabot.yml`: add Caddy and its plugins to the comment that
      lists what is updated by hand

Test:

- [ ] The test engineer writes the tests of criteria 1 to 10 and 18 to 24.
      These existing tests are named to it for change:
      - those of `internal/config`, for the new settings;
      - the statements that need the owner, moved to `testdb.Owner`, in
        `internal/storage/migrations/check_test.go`,
        `internal/admin/concurrency_integration_test.go`,
        `internal/gameservice/admindelete_test.go`,
        `internal/gameservice/failure_test.go` and
        `internal/gameservice/standin_test.go`;
      - in `internal/stagingcheck`, the value of `MIGRATE_DATABASE_URL` in
        `deploy_test.go`, which becomes
        `postgres://nommie_app@postgres:5432/nosuchdb`, and `copyDir` in
        `helpers_test.go`, which leaves out `.env` files
- [ ] The implementation session changes `cmd/server/database_test.go`, the
      sixth file that needs the owner
- [ ] Show criteria 12 to 16 by hand
- [ ] `scripts/test`, `scripts/lint`, `scripts/generate --check`,
      `scripts/vuln`, `scripts/test e2e`

Before review, with the person who runs the site, who types every
credential and value themselves:

- [ ] At Cloudflare: a token limited to the one zone, with Zone Read and DNS
      Edit. Public staging's own, not production's
- [ ] At Google: a client for public staging, with the redirect address
      `https://<the site's name>/api/auth/callback`
- [ ] `deploy/staging.env`, from the example; the four secrets, each with
      `docker secret create nommie-staging_<name> -`; a copy of all of them
      in the password manager
- [ ] The router forwards TCP 443 to the development machine, and its
      firewall lets it in. Ports 8443 and 8091 are not forwarded: the fake
      provider signs in anyone
- [ ] A trial from the working tree:
      `IMAGE_TAG=$(scripts/build-images --allow-dirty | tail -n 1) deploy/deploy staging`,
      then criteria 25 to 30. Only this trial deploys uncommitted work to it

Documents:

- [ ] `docs/staging.md` covers both stagings: the files, the rule that finds
      them, the secrets, Caddy's image, who runs as root, the shared rate
      limit, and for public staging how to set it up, deploy it, take it
      down, replace a secret and change the allowlist. Also: while the
      schema is edited in place, a changed schema means removing the stacks
      and the volume `nommie-staging_postgres-data` before the deploy.
      `nommie-staging_caddy-data` is kept, since Let's Encrypt limits how
      often a certificate is issued
- [ ] `docs/sign-in.md`, `docs/testing.md`, `docs/architecture.md`,
      `docs/development.md` and `docs/worktrees.md`, where they name a
      setting, a role or a file that changed
- [ ] What every checkout must do once: take the new lines of `.env.example`
      into `.env`, and run `just staging-reset`, because Caddy's old volume
      belongs to root
- [ ] `docs/rewrite/decisions.md`: D-06 says that local staging's file for
      the dynamic DNS block holds a comment, not that it is empty; D-44 and
      D-47 say that public staging's and production's values are in a file
      that git ignores, and D-44 also that development reads credentials
      from files too
- [ ] `docs/setup/`: the back end and deployment tracks and the handover's
      status line and order of work. Step 9's list loses the two roles
- [ ] The three ADRs, after the code is finished and before the review

After the merge:

- [ ] From a clean `main`:
      `IMAGE_TAG=$(scripts/build-images | tail -n 1) deploy/deploy staging`

## Notes
