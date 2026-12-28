# 67. Each deploy writes its report into the database, through psql in Postgres

Status: accepted, on 2026-12-22; amended on 2026-12-23; amended on 2026-12-24; amended on
2026-12-25; amended on 2026-12-28

## Context
Whether a deploy ran, how it ended, and where the environment then stood
could be seen only on the host: `deploy/scripts/status`, the poller's log
and the kept container of the last automatic deploy. The admin page is
the place an admin looks, but the backend holds no Docker socket and must
not, so what the page shows has to be handed to the database by something
that can read the host.

The deployer can. It already holds the host's Docker socket, which amounts
to root on the host and to every secret, and every deploy, started by a
person or by the poller, on every environment, runs
`deploy/scripts/deploy`.

## Decision
- As it ends, if it held the environment's lock, `deploy/scripts/deploy`
  writes its report, from the trap on exit, once the lock is released,
  success or failure: its exit code, who started it, the tag and the version, and
  what `deploy/scripts/status` then prints. Only the deploy writes those; the
  poller does not report between deploys.
- The report replaces the one row of `deploy_report`. It is written with
  `psql` run in Postgres's own container through `docker exec`, signed in as
  the schema's owner, `nommie`; the deploy reads the schema record the same
  way. The restricted role only reads the report, and a deploy should not
  depend on the settings of a role that its own migration step is about to
  set. The Postgres image trusts any
  connection made inside its container (`local all all trust`, written when
  the volume is first set up), so the deployer needs no client and no
  password. Every value is a `psql` variable, quoted by `psql`.
- Writing the report never changes how the deploy ends. A failure to store
  it is logged; the exit code is as it would have been. The lock is
  released first, since the report may take longer than the 10 seconds
  `docker stop` allows before it kills the deploy, and a lock left held
  never expires. Both `status` and the write are bounded by `REPORT_TIMEOUT`,
  and `status` bounds its question to the registry within that.
- The deploy's log gets one line of the report: how the deploy ended, who
  started it, the tag and the version. An automatic deploy's reaches Loki
  with its container's log.
- A hold by the poller (record 50) is three more columns of that row, its time,
  the version and what it lacks, null when there is none. The poller sets them,
  `resume` clears them, and a deploy's report replaces them. They are a copy
  for the page: the backend's labels are what holds, so a write that fails is
  only logged.

## Alternatives rejected
- **A hold in a table of its own.** It needs its own grants and query, and
  would not go when a deploy replaces the report.
- **The poller rewriting the stored `status`.** The page dates it by the
  deploy.
- **The poller writing on each look.** It would keep the report current
  between deploys, at the cost of running `status` every interval, which
  almost always finds nothing, and environments that do not poll would
  have no report.
- **Sending the report to the backend.** It needs a route reachable from
  the stack's network alone, a secret shared by the deployer and the
  backends in every environment, and a new input to validate.
- **A Postgres client in the deployer's image, with the database's
  password.** Weight in the image, and a secret handed to it, for what
  `docker exec` already reaches.
- **`psql` as the restricted role `nommie_app`.** It only reads the
  report, and the deploy would depend on that role's settings.
- **Writing the report before releasing the lock,** so that no other
  deploy could write in between: a stop during a slow report would leave
  the lock held.
- **Writing only after a deploy that succeeds.** The failures are what the
  page is for.
- **A history of reports.** One row needs no pruning or paging; while
  monitoring runs, Loki holds how each automatic deploy ended.
- **Printing what `status` says to the log too.** It pushes a failed
  deploy's error off the screen, its emails must be masked, and
  `deploy/scripts/status` prints it whenever it is wanted.

## Consequences
- Every environment, local staging included, has a report after its first
  deploy with this table, and the staging check reads it.
- The report is of the last deploy, not of now: a version tagged since, a
  poller that stopped, or `values set` show only after the next deploy.
- A deploy by hand that fails while the poller's hold stands clears the
  columns; its own `held:` line still gives the reason.
- The write depends on the image's local trust rule. A change to how local
  connections sign in stops the report being stored; the deploy logs it,
  and `deploy/postgres.yaml` says so beside the service.
- A deploy killed outright writes nothing, and the page keeps the report
  before it. A deploy that takes the lock and ends within the seconds
  another's report takes can have its own report overwritten by that one.
- Every public deploy's report asks the registry for the highest version,
  so `--images-on-host` pulls nothing and asks about no image, but its
  report still asks the registry and reads `unknown` when it cannot answer.
