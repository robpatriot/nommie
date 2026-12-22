# Running a public environment

What to do, on the host, to run a public environment. Each task says when,
what to type and what shows it worked; why it works so is in
`docs/deployment.md`, linked from each task. The examples use `staging`;
another environment is named in its place.

## Before you start

The host must meet the requirements in `docs/deployment-host.md`: Linux
with Docker and Swarm, the ports, outbound access and the Cloudflare zone.
Beyond Docker, nothing is installed on the host: every command is the
deployer image's, and the deployer is the standard way in. The scripts in a
checkout serve local staging, and emergencies (see "Deploy images built
elsewhere"). Define it once in the shell (or in the shell's profile):

```
deployer() {
  docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
    "nommie-deployer:${2:?name an environment}" "$@"
}
```

`deployer <command> staging` runs the deployer of what was last deployed
to staging: each deploy names its own deployer image
`nommie-deployer:staging` on the host. `deployer --help staging` lists the
commands. Before the first deploy, and whenever that name is gone, the
deployer is run by a version's name, in the long form:

```
docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:v2027.3.1 <command> staging
```

## Setting up

Once for each environment, by whoever runs the site, who types every value
and credential.

1. Swarm on, kept to the host:

   ```
   docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1
   ```
2. The first version, tagged and pushed as in "Release a version" (below),
   and its release workflow passed, so that its deployer is in the
   registry.
3. At Cloudflare, an API token limited to the site's zone, with Zone Read
   and DNS Edit: the environment's own, not another's.
4. At Google, an OAuth client of the web type, with the redirect address
   `https://<the site's name>/api/auth/callback/google`.
5. The values: a copy of `deploy/public.env.example` with every value
   filled in, stored with the first version's deployer:

   ```
   docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
     ghcr.io/robpatriot/nommie-deployer:v2027.3.1 values staging set < staging.env
   ```

   `set` names every fault of a faulty file. Keep the copy off the host,
   with the environment's credentials, and delete it from the host.
6. The four secrets, each pasted at a silent prompt, so that it is never
   written to a file or the shell's history, and holds no newline:

   ```
   for name in database_owner_password database_password google_client_secret cloudflare_api_token; do
     read -rsp "$name: " value && echo &&
       printf '%s' "$value" | docker secret create "nommie-staging_$name" - >/dev/null
   done; unset value
   ```

   A copy off the host is optional: every one can be made again (see
   "Replace a secret").
7. The router forwards TCP 443 to the host, and the host's firewall lets it
   in. Port 80 may be forwarded too, for the redirect to https. On the
   development machine, ports 8443 and 8091 are never forwarded: local
   staging's fake provider signs in anyone.

Then deploy the first version:

```
docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:v2027.3.1 up staging
```

From then on `deployer` runs the deployer of the version deployed.
To turn polling on, store the values with `SITE_DEPLOYS=poll` before that
deploy, which starts the poller, and `resume` after it. ([The files](deployment.md#the-files),
[Secrets](deployment.md#secrets), [Polling](deployment.md#polling))

## Everyday

### Release a version

When: a commit on `main` has passed CI and should go out.

```
git tag v2027.3.1 <commit>        # from any checkout
git push origin v2027.3.1
```

With polling on, the poller deploys it within `SITE_POLL_INTERVAL` seconds. Without,
or to deploy at once:

```
deployer up staging v2027.3.1
```

The deployer of what runs hands over to that version's, which does the
deploy. Done when the deploy ends with no error, and `status` says `running:`
with the commit and `version:` with the version. A deploy by hand holds the environment: see "Resume
polling". Versions are `vYYYY.M.N`, or `vYYYY.M.N-rc.N` for a candidate.
A commit that changed documents alone has no images; tag one that changed
code.

A version that removes from the schema waits for the version before it to
run everywhere. To check a jump over versions, in a checkout of the version
to deploy:

```
scripts/check-removals <the version now running>
```

([Versions and the deployer](deployment.md#versions-and-the-deployer),
[Publishing](deployment.md#publishing),
[Changing the schema](deployment.md#changing-the-schema))

### See what runs

```
deployer status staging
```

It says the commit running and, on its line `version:`, the version it was
deployed as (`none` when deployed by commit), on `last deployed:` the
version and commit the last deploy brought up, kept while the site is
down, whether the environment is
held or polls, the highest version on offer and how the
last automatic deploy ended. To check that the site opens from outside,
from a device off the home network:

```
curl https://<the site's name>/api/version
```

which answers with the same commit.

### Roll back

When: the version running is wrong and the one before was right.

Tag the earlier commit with a new version and release it as above. Only one
version back; the database stays as it is.
([Rolling back](deployment.md#rolling-back))

### Resume polling

When: a deploy by hand, or a failed one, has held the environment and the
site is right again.

```
deployer resume staging
```

Done when `status` says `held: no`. The poller then deploys the next new
version. ([The hold](deployment.md#the-hold))

## When something goes wrong

Start with `status`. Then:

| What you see | What to do |
|---|---|
| `last automatic result: failed` | Read why: `docker logs nommie-staging-automatic-deploy`, and `docker service logs nommie-staging_poller`. The poller never retries a version: fix it in a new version, or deploy one by hand. ([Polling](deployment.md#polling)) |
| A deploy fails naming services rolled back | Swarm has put back what ran before; the site serves the old version. The deploy held the environment. Read the service's log (`docker service logs nommie-staging_<service>`), fix in a new version, then `resume`. ([A deploy](deployment.md#a-deploy)) |
| A deploy says the environment may not be held | An update or rollback was still going. Check `held:` in `status`, a minute later; `resume` once the site is right. |
| A deploy fails naming Caddy with Caddy's error | Caddy refused the new configuration and still serves the old one. Fix it in a new version. |
| A deploy is refused because the lock is held | Another deploy is running: wait. If none is (one was killed, or the host lost power), `deployer unlock staging`. ([The lock](deployment.md#the-lock)) |
| A deploy is refused as `absent` | CI has not finished, a job failed, or the commit changed documents alone. |
| A deploy is refused as `denied`, or the registry is down | Deploy images built elsewhere (below). |
| `deployer` says `Unable to find image 'nommie-deployer:staging'` | The name each deploy gives its deployer is gone, as after `docker image prune -a`. Run the command in the long form of "Before you start", with the version `last deployed:` showed, or the newest in the registry; the next deploy names it again. |

### Change a value

When: the allowlist, the admin or another `SITE_` value changes.

```
deployer values staging show > staging.env
# edit staging.env
deployer values staging set < staging.env
deployer up staging
rm staging.env
```

`set` refuses a faulty file, naming each fault, and keeps what was stored.
Then `resume`, if the environment polls. The allowlist applies only to
accounts created after it. The site stays up, but for a few seconds when the
name or the DNS record changes.
([Where each setting comes from](deployment.md#where-each-setting-comes-from),
[The files](deployment.md#the-files))

### Replace a secret

When: a credential leaked or expired. Make the new one at its provider
first (Google, Cloudflare). About a minute down.

For the owner's database password, `database_owner_password`, first set it
in Postgres while the site runs, since Postgres takes the secret only when
its volume is new. Over the socket inside the Postgres container no
password is asked, so this works even when the old one is lost:

```
docker exec -it $(docker ps -q --filter name=nommie-staging_postgres) psql -U nommie -d nommie
```

and there `ALTER ROLE nommie PASSWORD '…';`. Then, for any secret:

```
deployer down staging
docker secret rm nommie-staging_<name>
read -rsp "<name>: " value && echo &&
  printf '%s' "$value" | docker secret create nommie-staging_<name> - >/dev/null; unset value
deployer up staging
```

A new password for the restricted role takes effect with that deploy.

Then `resume`, if the environment polls.
([Secrets](deployment.md#secrets))

### Deploy images built elsewhere

When: the registry or GitHub cannot serve the images.

On any machine with a clean checkout of the commit, build them under the
published names, copy them to the host and deploy with that commit's
deployer, which then asks no registry:

```
tag=$(scripts/build-images --public | tail -n 1)
caddy=$(sha256sum deploy/Dockerfile.caddy | cut -c1-12)
p=ghcr.io/robpatriot
docker save $p/nommie-caddy:$caddy $p/nommie-frontend:$tag $p/nommie-deployer:$tag \
  $p/nommie-backend:$tag | ssh <host> docker load
ssh <host> docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
  $p/nommie-deployer:$tag up staging --images-on-host
```

The deploy is refused naming each image missing from the host. On the host
itself, a clone with git and Docker builds and deploys in one step:

```
IMAGE_TAG=$(scripts/build-images --public | tail -n 1) deploy/scripts/deploy staging
```

Pulls from the registry replace these images later.
([Images built elsewhere](deployment.md#images-built-elsewhere))

### Take it down

```
deployer down staging
```

The volumes, the secrets and the values are kept, and `status` says on
`last deployed:` what comes back. Bring it back with `deployer up staging`,
then `resume`, if the environment polls.

### Start again with a new database

When: before go-live, a version changed an earlier migration rather than
adding one.

Take it down as above, then:

```
docker volume rm nommie-staging_postgres-data
deployer up staging
```

To start on another version, `deployer up staging <version>`.

Then `resume`, if the environment polls. Keep `nommie-staging_caddy-data`:
it holds the certificate.
([Changing the schema](deployment.md#changing-the-schema))

## Elsewhere

- How it all works: `docs/deployment.md`.
- Monitoring and its logs: `docs/monitoring.md`.
- What the host must provide: `docs/deployment-host.md`.
