package deployer

// help describes the commands that a person or an environment's own services
// run. The commands and their flags are an interface between versions: the
// deployer and the poller of another version run up and check.
const help = `The deployer of one commit. It is run once for each command, with the socket of
the host's Docker. Each deploy names its own image nommie-deployer:<environment>
on the host, so the deployer of what an environment runs is started as:

  docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
    nommie-deployer:<environment> <command>

and before the first deploy, or when that name is gone, under a version's
name: <registry>/nommie-deployer:<version>. With DOCKER_HOST=ssh://<host>
the socket mounted is that host's own.

Commands:
  up <environment> [<version>] [--images-on-host]
                       deploy this commit's images: a first deploy, the same
                       again after down or a change of values, or another
                       version. For a public environment the images are first
                       brought to the host from the registry, whose holding
                       them is the proof that CI passed.
                       --images-on-host pulls nothing and asks the
                       registry about no image: every image must be on
                       the host already. Only the deploy's report asks it,
                       for the highest version, and reads unknown when it
                       cannot answer. Refused with
                       DEPLOY_STARTED_BY=automatic.
                       With a version, it hands over to that version's
                       deployer, since a deployer deploys only its own
                       commit: it pulls that image (for local staging, and
                       with --images-on-host, it must be on the host already)
                       and runs up <environment> in a container of it,
                       nommie-<environment>-up, passing on --images-on-host,
                       a TERM or INT, and its exit code.
  down <environment>   take the site down, keeping its data, secrets and
                       values; up brings it back
  resume <environment> lift the hold on the environment
  unlock <environment> remove a lock left by a deploy killed outright
  check <environment>  say what this commit's deploy needs that the
                       environment lacks; the poller of another version
                       runs it
  values <environment> show|set
                       show or store the environment's values; set
                       reads standard input, which docker run passes on
                       with -i
  status <environment> say where the environment stands: what runs, what
                       was last deployed, whether it is held or polls, how
                       the last automatic deploy ended, the registry, the
                       number of backends, whether the secrets exist, and
                       the stored values with what the next deploy changes
  poll <environment> [--once]
                       deploy each new version the environment accepts: what
                       the poller's service runs. --once looks once and exits
  monitoring <environment> up
                       start the environment's monitoring, or update it to
                       this version's files, and wait until it is ready.
                       When a container is not, the end of its log is printed
                       and it is left: down and then up starts afresh.
                       Grafana is then at http://localhost:<port> on the host
                       alone, with no sign-in: port 3000 for local, 3001 for
                       staging, 3002 for production, 3003 for any other.
                       No deploy starts, updates or waits for monitoring.
  monitoring <environment> down
                       remove its containers and networks, keeping its
                       volumes, so the logs and metrics are there at the
                       next up
  monitoring <environment> logs <service>|<LogQL> [logcli flags]
                       print the lines of a service, such as backend, or of a
                       LogQL query, an argument that begins with {. All that
                       follows goes to logcli query unchanged: --since,
                       --limit, --output=jsonl, --forward, --tail and the rest

Settings, passed with -e:
  BACKEND_REPLICAS     the number of backends, for local staging alone, 1 when
                       unset. A public environment runs its stored
                       SITE_BACKENDS.
  DEPLOY_STARTED_BY    manual, a person, when unset, or automatic. A deploy by
                       a person holds the environment until resume.
  REGISTRY_USER, REGISTRY_PASSWORD
                       what a token of the registry is asked for with. Unset,
                       it is asked for anonymously.
  LOCK_ID              for down: the caller holds the environment's lock, so
                       none is taken.
  ROLLBACK_TIMEOUT, POLLER_TIMEOUT, REPORT_TIMEOUT, DOWN_TIMEOUT
                       the seconds up waits for a rollback (120), for the
                       poller (60) and for each step of its report (30), and
                       down for the networks to go (60)
  ACCEPTS, POLL_INTERVAL, CHECK_TIMEOUT
                       for poll, set by the stack from the stored values

Exit: 0 done, 1 refused or failed, 2 usage error; of check, 3 when something is
lacking.
`
