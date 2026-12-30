# Running a public environment

What to do, on the host, to run a public environment. Each task says when,
what to type and what shows it worked; why it works so is in
`docs/deployment.md`, in the header of each script under `deploy/scripts/`
and in the comments of `internal/deployer`. The examples use `staging`;
another environment is named in its place. `vX.Y.Z` stands for a version.

A new environment is set up once, before anything else here: see "Setting
up", at the end.

## Before you start

The host must meet the requirements in `docs/deployment-host.md`: Linux
with Docker and Swarm, the firewall, the ports, the address and outbound
access.
Beyond Docker, the host's two jobs and the `age` that the backup needs,
nothing is installed on the host: every command is the deployer image's, and
the deployer is the standard way in. The scripts in a
checkout serve local staging and, in an emergency, build the images (see
"Deploy images built elsewhere"). Define it once in the shell (or in the shell's profile):

```
deployer() {
  docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
    "nommie-deployer:${2:?name an environment}" "$@"
}
```

`deployer <command> staging` runs the deployer of what was last deployed
to staging: each deploy names its own deployer image
`nommie-deployer:staging` on the host. `deployer --help staging` lists the
commands.

## Everyday

### Release a version

When: a commit on `main` has passed CI and should go out.

```
git tag vX.Y.Z <commit>        # from any checkout
git push origin vX.Y.Z
```

With polling on, the poller deploys it within `SITE_POLL_INTERVAL` seconds. Without,
or to deploy at once:

```
deployer up staging vX.Y.Z
```

The deployer of what runs hands over to that version's, which does the
deploy. Done when the deploy ends with no error, and `status` says `running:`
with the commit and `version:` with the version. A deploy by hand holds the environment: see "Resume
polling". Versions are `vYYYY.M.N`, or `vYYYY.M.N-rc.N` for a candidate.
A commit that changed documents alone has no images; tag one that changed
code. A release tagged on the commit of the candidate that runs changes
nothing by itself: `version:` stays at the candidate until the release is
deployed by hand.

A version may be skipped, unless the one running could not live with the new
version's database. The deploy is then refused with nothing changed, and
says which version to deploy first; the poller takes that step by itself.

### See what runs

```
deployer status staging
```

Read these lines:

| Line | When all is well | Otherwise |
|---|---|---|
| `running:`, `version:` | The commit and version released | `version: none`: deployed by commit, not by a version |
| `held:` | `no`, when the environment polls | `yes`: a deploy by hand held it; `resume` once the site is right. `yes` with a version and what it needs: see "When something goes wrong" |
| `polling:` | `on`, when the environment polls | `not running`: read `docker service logs nommie-staging_poller` |
| `last automatic result:` | `succeeded` | `failed`: see "When something goes wrong" |
| `secrets:` | `all present` | `missing` and their names: make them as in "Setting up" |
| `SITE_` lines | A value alone | `<in effect> -> <stored>`: the next deploy changes it |

`schema:` says how far back a version can be deployed over the database as
it is: `serves back to` and a version, `serves every earlier version` or
`serves no earlier version`. `last deployed:` names what `deployer up staging` brings back after the
site is taken down, and `highest:` the newest version the environment
accepts.

Nothing sends a message when an automatic deploy fails or the poller holds
the environment: `status`, the admin page's Deploys tab and the poller's log
are where it shows.

Then check that the site opens from outside, from a device off the home
network:

```
curl https://<the site's name>/api/version
```

It answers with the commit `running:` names.

### Roll back

When: the version running is wrong and the one before was right.

Tag the earlier commit with a new version and release it as above. The
database stays as it is. The version before always works; one further back
is refused, with nothing changed, when it could not live with the database.
`schema:` in `status` says how far back is possible. A version without
`SITE_DNS_RECORD` keeps the record dynamically whatever is stored, and needs
a `SITE_DNS_ZONE` and a `SITE_DNS_LABEL`, the record's label in the zone:
before rolling back to one, store values in its own example's form, and once
a version with the setting runs again, store values in this one's and check
the record at Cloudflare. A version up to `v2026.12.6` has no deployer and
cannot be deployed. A version without `SITE_BACKENDS` runs one backend
whatever is stored: `docker service scale nommie-staging_backend=<number>`
brings the others back, and that version's poller keeps the number.

### Resume polling

When: a deploy by hand, or a failed one, has held the environment and the
site is right again; or the poller held it, and what the version needs is
stored.

```
deployer resume staging
```

Done when `status` says `held: no`. The poller then deploys the next new
version, or holds the environment again if that still lacks something.

## When something goes wrong

Start with `status`. Then:

| What you see | What to do |
|---|---|
| `last automatic result: failed` | Read why: `docker logs nommie-staging-automatic-deploy`, and `docker service logs nommie-staging_poller`. The poller never retries a version: fix it in a new version, or deploy one by hand. |
| `held: yes`, naming a version and what it needs | That version lacks a stored value or a secret, and the poller waits for it. Store a value as the end of "Change a value" says, with that version in place of the commit; make a secret as in "Setting up". Then `resume`: the version is deployed by itself. |
| The poller's log says that what a version needs could not be checked | The poller asks again at each look. If it goes on, the log gives the reason: Docker did not answer, or that version's deployer is at fault, which a new version fixes. |
| A deploy fails naming services rolled back | Swarm has put back what ran before; the site serves the old version. The deploy held the environment. Read the service's log (`docker service logs nommie-staging_<service>`), fix in a new version, then `resume`. When going back to a version that has no `deploy/postgres.yaml`, whose deploy replaces Postgres and the backends at once, deploy that version a second time first. ([A deploy](deployment.md#a-deploy)) |
| A deploy says the environment may not be held | An update or rollback was still going. Check `held:` in `status`, a minute later; `resume` once the site is right. |
| A deploy fails naming Caddy with Caddy's error | Caddy refused the new configuration and still serves the old one. Fix it in a new version. |
| `docker service ps nommie-staging_<service>` shows a task that ended with exit code 137, or Postgres's log says a process was terminated by signal 9 | The service probably reached its memory limit. It has started again by itself; if it recurs, raise the limit in its stack file in a new version. ([When a service reaches its memory limit](deployment.md#when-a-service-reaches-its-memory-limit)) |
| A deploy fails naming `nommie-staging_postgres`, before the migration | Swarm has put Postgres back as it was and nothing else changed. Read `docker service logs nommie-staging_postgres`, fix in a new version. ([A deploy](deployment.md#a-deploy)) |
| A deploy is refused because the lock is held | Another deploy is running: wait. If none is (one was killed, or the host lost power), `deployer unlock staging`. ([The locks](deployment.md#the-locks)) |
| A deploy is refused, and names a version to deploy first | The new version's database could not serve the one running. Deploy a version from the one named onwards, then this one. ([What a deploy refuses](deployment.md#what-a-deploy-refuses)) |
| A deploy is refused, and names a version to deploy instead | The rollback goes too far back for the database: deploy a version from the one named onwards. |
| A deploy is refused, and says to start again with a new database | Before go-live, an earlier migration was changed: see "Start again with a new database" below. |
| A deploy is refused because an image carries no record or commit time | The image predates both, or was not built by `scripts/build-images`: release its commit's work as a new version. If it is the one running, take the site down and deploy again. A migration that then fails, saying that the database must be started again, means "Start again with a new database" below. |
| A deploy is refused because the schema record cannot be read | Postgres did not answer: read `docker service logs nommie-staging_postgres`, then deploy again. |
| The poller's log says no version may be deployed | Each version it passed over is named with its reason, in the words of a refused deploy: do as the row above for that reason says. |
| A deploy is refused as `absent` | CI has not finished, a job failed, or the commit changed documents alone. |
| A deploy is refused as `denied` | A package at GitHub is still private: each is set public by hand, once. |
| The registry is down | Deploy images built elsewhere (below). |
| `deployer` says `Unable to find image 'nommie-deployer:staging'` | The name each deploy gives its deployer is gone, as after `docker image prune -a`. Run the command in the long form of "Setting up", with the version `last deployed:` showed, or the newest in the registry; the next deploy names it again. |

If `docker service logs <name>` seems to stop early, which it can do without
an error, list the containers with
`docker ps --all --filter label=com.docker.swarm.service.name=<name>` and read
one with `docker logs <container>`.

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
name changes, since Caddy is then replaced; the other values replace only the
backends or the poller, or are reloaded by Caddy. `SITE_BACKENDS` says how
many backends run: a number set with `docker service scale` lasts until the
next deploy.

When a version needs a new value, store it before the version is tagged.
Otherwise the poller holds the environment until the value is stored and
`resume` is run; `up` is not needed. The
deployer that runs refuses a name it does not know, so once CI has published
the new commit's images, store the values with that commit's own:

```
docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:<commit> values staging set < staging.env
```

### Take it down

```
deployer down staging
```

The volumes, the secrets and the values are kept, and `status` says on
`last deployed:` what comes back. Bring it back with `deployer up staging`,
then `resume`, if the environment polls.

A browser that has visited the site uses https alone for its name for a year
from the last visit, so whatever next answers on that name needs a valid
certificate.

### Start again with a new database

When: before go-live, a version changed an earlier migration rather than
adding one, and its deploy is refused saying so. The data is lost.

Take it down as above, then:

```
for i in $(seq 60); do
  [ -z "$(docker ps -aq --filter volume=nommie-staging_postgres-data)" ] && break
  sleep 1
done
docker volume rm nommie-staging_postgres-data && deployer up staging
```

`down` returns before Swarm has removed Postgres's container, and the volume
cannot be removed while a container holds it: the loop waits up to a minute
until none does. If one still holds it, the removal fails and says so, and
nothing is deployed.

To start on another version, such as one whose deploy was refused, end the
last line with `deployer up staging vX.Y.Z` instead.

Then `resume`, if the environment polls. Keep `nommie-staging_caddy-data`:
it holds the certificate.
([A new database before go-live](deployment.md#a-new-database-before-go-live))

### Restore a backup

When: the data is lost or wrong, or to prove that a backup can be restored.
Everything since the backup is lost. The dump is loaded beside the live
database, which is untouched until step 5, so a trial is steps 1 to 4. The
backups are set up in `docs/deployment-host.md`, "Back up the database each
night".

On a new host, or with the volume lost, first set the site up and deploy it
(`deployer up staging`, or "Setting up"), at the version that ran when the
backup was made or a later one, then install `age` and mount the stick.

1. Choose a dump, named by its time in UTC:

   ```
   sudo ls -l /mnt/nommie-backup
   dump=/mnt/nommie-backup/nommie-staging-<time>.dump.age
   ```
2. Paste the private key, the line that starts `AGE-SECRET-KEY-`, at a
   silent prompt:

   ```
   read -rsp "key: " key; echo
   ```
3. Load the dump into a database of its own, then forget the key:

   ```
   postgres=$(docker ps -q --filter name=nommie-staging_postgres)
   docker exec "$postgres" createdb -U nommie -T template0 nommie_restore
   sudo cat "$dump" | age -d -i <(printf '%s\n' "$key") |
     docker exec -i "$postgres" pg_restore -U nommie -d nommie_restore --single-transaction --exit-on-error
   unset key
   ```

   It prints nothing when it works. After an error the database is empty:
   drop it as in step 4 and start again.
4. Compare what it holds with the live database:

   ```
   for db in nommie nommie_restore; do
     docker exec "$postgres" psql -U nommie -d "$db" -c 'SELECT (SELECT count(*) FROM users) AS users, (SELECT count(*) FROM games) AS games, (SELECT max(created_at) FROM games) AS newest_game'
   done
   ```

   A trial ends here. Drop the copy:

   ```
   docker exec "$postgres" dropdb -U nommie nommie_restore
   ```
5. Stop the backends and the poller, which takes the site down, and swap the
   two databases:

   ```
   docker service scale nommie-staging_backend=0 nommie-staging_poller=0
   docker exec "$postgres" psql -U nommie -d postgres -c 'ALTER DATABASE nommie RENAME TO nommie_before_restore; ALTER DATABASE nommie_restore RENAME TO nommie'
   ```

   Both are renamed or neither is.
6. Bring the site back, which also brings an older backup's schema up to
   date, then `resume`, if the environment polls:

   ```
   deployer up staging
   ```

   A page left open may still show a game as it was: reload it.
7. Once the site is right, drop the old database. Until then, step 5 with
   the names exchanged undoes the restore:

   ```
   docker exec "$postgres" dropdb -U nommie nommie_before_restore
   ```

### Replace a secret

When: a credential leaked or expired. Make the new one at its provider
first (Google, Cloudflare). About a minute down.

1. Name the secret to replace: one of `database_owner_password`,
   `database_password`, `google_client_secret` or `cloudflare_api_token`.
   A new `database_password` is printable ASCII: letters, digits, spaces and
   the usual punctuation, with no accents. The deploy fails with any other.

   ```
   name=google_client_secret
   ```

   A new database password, either one, is generated, never made up:

   ```
   head -c 32 /dev/urandom | base64
   ```
2. For `database_owner_password` alone, set the new password in Postgres
   first, while the site runs: Postgres takes the secret only when its
   volume is new. Find the id of the Postgres container:

   ```
   postgres=$(docker ps -q --filter name=nommie-staging_postgres)
   ```

   Open Postgres in it. Over the socket inside the container no password is
   asked, so this works even when the old one is lost:

   ```
   docker exec -it "$postgres" psql -U nommie -d nommie
   ```

   There, type `\password nommie`, give the new password twice (it is not
   shown), then `\q`.
3. Take the site down:

   ```
   deployer down staging
   ```
4. Remove the old secret:

   ```
   docker secret rm "nommie-staging_$name"
   ```
5. Paste the new value at a silent prompt, so that it is never shown or
   kept in the shell's history:

   ```
   read -rsp "$name: " value; echo
   ```
6. Store it, then forget it:

   ```
   printf '%s' "$value" | docker secret create "nommie-staging_$name" -
   unset value
   ```

   Docker prints the new secret's id.
7. Bring the site back, then `resume`, if the environment polls:

   ```
   deployer up staging
   ```

   A new password for the restricted role, `database_password`, takes
   effect with this deploy.

([Secrets](deployment.md#secrets))

### Deploy images built elsewhere

When: the registry or GitHub cannot serve the images.

The images are built under the names the registry would give them, put on
the host, and deployed by that commit's deployer, which then pulls nothing.
Use any machine with Docker, Go and a clean checkout of the commit to deploy,
in its top folder.

1. Build the images. The script prints their tag, the commit's id, as its
   last line; keep it:

   ```
   tag=$(scripts/build-images --public | tail -n 1)
   ```

   The build reads the version tags from GitHub. If it cannot, bring the
   checkout's tags as near to complete as you can and add
   `--tags-as-held`: the deploy then warns that its check of the database
   may have missed a version.
2. On the host itself, deploy them, and stop here:

   ```
   docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
     "$(cat deploy/registry)/nommie-deployer:$tag" up staging --images-on-host
   ```

   On another machine, go on.
3. Caddy's image is tagged with the first twelve characters of its
   Dockerfile's SHA-256, not the commit:

   ```
   caddy=$(sha256sum deploy/Dockerfile.caddy | cut -c1-12)
   ```
4. The names' prefix, as written in `deploy/registry`, and the host to
   reach by SSH:

   ```
   registry=ghcr.io/robpatriot
   host=<the host's SSH name>
   ```
5. Copy the four images to the host:

   ```
   docker save "$registry/nommie-backend:$tag" "$registry/nommie-frontend:$tag" \
     "$registry/nommie-deployer:$tag" "$registry/nommie-caddy:$caddy" |
     ssh "$host" docker load
   ```
6. Deploy them with that commit's deployer:

   ```
   ssh "$host" docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
     "$registry/nommie-deployer:$tag" up staging --images-on-host
   ```

   The deploy is refused naming each image missing from the host.

Pulls from the registry replace these images later. As a last resort,
`--allow-dirty` beside `--public` builds a checkout with local changes.

## Setting up

Once for each environment, by whoever runs the site, who types every value
and credential.

Until the first deploy, and whenever the name `nommie-deployer:staging` is
gone, the `deployer` function has no image to run. The deployer is then run
by a version's name, in the long form, here with the newest version
released:

```
docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:vX.Y.Z <command> staging
```

1. Swarm on, kept to the host, with `--default-addr-pool` added when the
   host's own networks use part of `10.0.0.0/8`
   (`docs/deployment-host.md`):

   ```
   docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1
   ```
2. At Cloudflare, an API token limited to the site's zone, with Zone Read
   and DNS Edit: the environment's own, not another's. A token's narrowest
   scope is a whole zone, so whoever holds it can change every name there:
   the site is best in a zone, normally a domain, that holds no mail and no
   other site.
3. At Google, an OAuth client of the web type, with the redirect address
   `https://<the site's name>/api/auth/callback/google`.
4. The values: copy `deploy/public.env.example`, from the repository, to
   `staging.env`, fill in every value, and store it:

   ```
   docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
     ghcr.io/robpatriot/nommie-deployer:vX.Y.Z values staging set < staging.env
   ```

   `set` names every fault of a faulty file. Keep the copy off the host,
   with the environment's credentials, and delete it from the host.
   `SITE_DNS_RECORD=dynamic` has Caddy keep the site's record on the host's
   outbound address. For a host whose address is fixed, or whose outbound
   connections leave from another, write `manual` and set the record at
   Cloudflare by hand to the host's address.
5. The four secrets. Generate each of the two database passwords, never
   the same one twice, with:

   ```
   head -c 32 /dev/urandom | base64
   ```

   The other two come from steps 2 and 3. Each is pasted at a silent prompt,
   so that it is never written to a file or the shell's history, and holds
   no newline. `database_password` is printable ASCII: letters, digits,
   spaces and the usual punctuation, with no accents. The first deploy fails
   with any other:

   ```
   for name in database_owner_password database_password google_client_secret cloudflare_api_token; do
     read -rsp "$name: " value && echo &&
       printf '%s' "$value" | docker secret create "nommie-staging_$name" - >/dev/null
   done; unset value
   ```
6. The router forwards TCP 443 to the host, and the host's firewall lets it
   in. Port 80 may be forwarded too, for the redirect to https. On the
   development machine, ports 8443 and 8091 are never forwarded: local
   staging's fake provider signs in anyone.
7. Callers' real addresses reach the host's port 443, since the rate limits
   count by address. Docker Desktop hides them, so there this step is left
   out. Start a stock Caddy that answers with the address it sees:

   ```
   docker service create --name address-check \
     --publish mode=host,published=443,target=8080 \
     caddy:2 caddy respond --listen :8080 --body '{http.request.remote.host}'
   ```

   Call it from another machine on the host's network, then from the
   internet:

   ```
   curl http://<the host's address>:443/
   ```

   Each call answers with the caller's own address. If one answers with
   another, such as the router's or Docker's, do not deploy: a router that
   proxies the port must forward it instead. If the router is not the cause,
   Caddy has to run outside Swarm, in front of the stack, which needs
   building first. Either way, remove the check:

   ```
   docker service rm address-check
   ```

Then deploy the first version:

```
docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:vX.Y.Z up staging
```

From then on `deployer` runs the deployer of the version deployed.
To turn polling on, store the values with `SITE_DEPLOYS=poll` before that
deploy, which starts the poller, and `resume` after it.
([Secrets](deployment.md#secrets))

### Set up the host's own jobs

When: after the first deploy, which both need. `docs/deployment-host.md`,
"Setting up the host's jobs", has the nightly backup and the weekly deletion
of old images.

### Prove a new production host

On a new production host, confirm once, before the site is relied on:

- that the nightly backup runs by itself after a restart of the host
  (`docs/deployment-host.md`, "Back up the database each night");
- that a backup from the stick loads, with the key as it is kept: a trial of
  "Restore a backup";
- one emergency deploy, of images built on another machine ("Deploy images
  built elsewhere");
- with polling on, that a new version is deployed by itself, and the site
  stays up meanwhile unless Caddy is replaced;
- that an update that fails is rolled back by itself.
