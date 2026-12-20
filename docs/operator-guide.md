# Running a public environment

What to do, on the host, to run a public environment. Each task says when,
what to type and what shows it worked; why it works so is in
`docs/staging.md`, linked from each task. The examples use `staging`;
another environment is named in its place.

## Before you start

The host needs Docker and nothing else: every command is the deployer
image's. Define it once in the shell (or in the shell's profile):

```
deployer() {
  local v
  if [ "${1-}" = --at ]; then v=$2; shift 2
  else
    v=$(docker service inspect "nommie-$2_backend" \
      --format '{{index .Spec.Labels "nommie.version"}}') || return
    case $v in
      v*) ;;
      *)
        v=$(docker service inspect "nommie-$2_backend" \
          --format '{{.Spec.TaskTemplate.ContainerSpec.Image}}') || return
        v=${v%%@*}; v=${v##*:}
        ;;
    esac
  fi
  docker run --rm -i -v /var/run/docker.sock:/var/run/docker.sock \
    "ghcr.io/robpatriot/nommie-deployer:$v" "$@"
}
```

`deployer <command> staging` runs the deployer of what runs now, by the
version it was deployed as, or by its commit when it was deployed as none,
so `deployer deploy staging` deploys again what runs and keeps the version
`status` shows.
`deployer --at <version> <command> staging` runs that version's instead:
for a new version, and whenever nothing runs. `deployer --at <version>
--help` lists the commands.

## Everyday

### Release a version

When: a commit on `main` has passed CI and should go out.

```
git tag v2027.3.1 <commit>        # from any checkout
git push origin v2027.3.1
```

With polling on, the poller deploys it within a minute or two. Without,
or to deploy at once:

```
deployer --at v2027.3.1 deploy staging
```

Done when the deploy ends with no error, and `status` says `running:`
with the commit and `version:` with the version. A deploy by hand holds the environment: see "Resume
polling". Versions are `vYYYY.M.N`, or `vYYYY.M.N-rc.N` for a candidate.
A commit that changed documents alone has no images; tag one that changed
code. ([Deploying](staging.md#deploying), [Publishing](staging.md#publishing))

### See what runs

```
deployer status staging
```

It says the commit running and, on its line `version:`, the version it was
deployed as (`none` when deployed by commit), whether the environment is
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
([Rolling back](staging.md#rolling-back))

### Resume polling

When: a deploy by hand, or a failed one, has held the environment and the
site is right again.

```
deployer resume staging
```

Done when `status` says `held: no`. The poller then deploys the next new
version. ([The hold](staging.md#the-hold))

## When something goes wrong

Start with `status`. Then:

| What you see | What to do |
|---|---|
| `last automatic result: failed` | Read why: `docker logs nommie-staging-automatic-deploy`, and `docker service logs nommie-staging_poller`. The poller never retries a version: fix it in a new version, or deploy one by hand. ([Polling](staging.md#polling)) |
| A deploy fails naming services rolled back | Swarm has put back what ran before; the site serves the old version. The deploy held the environment. Read the service's log (`docker service logs nommie-staging_<service>`), fix in a new version, then `resume`. ([A deploy](staging.md#a-deploy)) |
| A deploy says the environment may not be held | An update or rollback was still going. Check `held:` in `status`, a minute later; `resume` once the site is right. |
| A deploy fails naming Caddy with Caddy's error | Caddy refused the new configuration and still serves the old one. Fix it in a new version. |
| A deploy is refused because the lock is held | Another deploy is running: wait. If none is (one was killed, or the host lost power), `deployer unlock staging`. ([The lock](staging.md#the-lock)) |
| A deploy is refused as `absent` | CI has not finished, a job failed, or the commit changed documents alone. |
| A deploy is refused as `denied`, or the registry is down | Deploy images built elsewhere (below). |

### Change a value

When: the allowlist, the admin or another `SITE_` value changes.

```
deployer values staging show > staging.env
# edit staging.env
deployer values staging set < staging.env
deployer deploy staging
rm staging.env
```

`set` refuses a faulty file, naming each fault, and keeps what was stored.
Then `resume`, if the environment polls. The allowlist applies only to
accounts created after it.
([The files](staging.md#the-files))

### Replace a secret

When: a credential leaked or expired. Make the new one at its provider
first (Google, Cloudflare). About a minute down.

```
deployer status staging    # note the version, or when it is not a vYYYY name, the commit under running:
docker stack rm nommie-staging-publish nommie-staging-migrate nommie-staging
docker secret rm nommie-staging_<name>
read -rsp "<name>: " value && echo &&
  printf '%s' "$value" | docker secret create nommie-staging_<name> - >/dev/null; unset value
deployer --at <what you noted> deploy staging
```

Taking the stack down removes what `deployer` reads the running version
from, hence `--at`.

Then `resume`, if the environment polls. The owner's database password
also needs changing in Postgres. ([Replacing a secret](staging.md#replacing-a-secret))

### Deploy images built elsewhere

When: the registry or GitHub cannot serve the images.

On any machine with a clean checkout of the commit, build them, copy them
to the host and deploy with that commit's deployer, which then asks no
registry. The commands are in
[Deploying images built elsewhere](staging.md#deploying-images-built-elsewhere).
Pulls from the registry replace them later.

## Elsewhere

- Setting up an environment, taking it down and a changed schema:
  [Public staging](staging.md#public-staging).
- Monitoring and its logs: `docs/monitoring.md`.
- What the host must provide: `docs/deployment-host.md`.
