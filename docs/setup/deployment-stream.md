# Deployment: steps 9 to 11

Nothing here is built. Read D-06, D-09, D-21, D-47 to D-50 and the open
items O-31 and O-32 before starting.

The build order ends with three deployment steps (D-47, D-51): step 9
deploys one backend by a script run on the host, and the first version goes
live there; step 10 makes deployment automatic; step 11 adds rolling updates
and the second backend instance in production. Steps 10 and 11 are learning
goals: explain the reasoning while building each of the three, since
understanding it is a goal, not only having it work. How step 11 works is
open (O-32) and is decided when it is reached.

## Step 9

- The production host is a shared machine, administered by someone else,
  that runs unrelated containers. Find out early what the deploying account
  may do there; O-31 depends on it.
- Step 10 adds only a trigger, so the deploy script is what it runs. Weigh
  expressing the order of a deploy in the compose file, with the backend
  starting only once the migration container has exited successfully, so
  that the script stays thin. D-47 requires the migration to be an explicit
  step that fails before any backend restarts; propose this with step 9's
  approach, and do not assume it.
- The frontend is published to a Docker volume by a one-shot step, last in
  a deploy and first in a rollback. A build's files are removed once it has
  been replaced for 30 days, and a page that finds one of its files missing
  asks the user to reload.
- Both database roles of D-47 arrive here. Until then one role owns the
  schema and runs the tests. When the second arrives, the test databases
  need its privileges granted too: default privileges belong to one
  database and are not copied from the server.
- Behind Caddy in production, as in development: forward `/api` alone, keep
  `/healthz` and `/readyz` private, and set `TRUSTED_PROXIES` to `private`
  (`backend-stream.md`, ninth pull request).

## Step 10

Discussed early and mostly decided (D-47, stage two): CI publishes each
merge's images to GitHub's registry; pushing a version tag points the
registry's `production` tag at that commit's images; a small script on the
host follows that tag and runs step 9's deploy script. Not every merge
deploys. What runs the script, how a failure is reported and whether the tag
may move back are open (O-31). No plan of pull requests is approved: propose
one when step 10 is reached.

## Step 11

What must stay compatible across a deploy is decided (D-47): old pages keep
working unless a change raises the compatibility number; an open page is
prompted to reload when the published build differs from its own; a
migration removes something only one deploy after the backend stopped using
it, which CI checks; a rollback goes back one deploy and never reverses a
migration.

Until step 11, build to the scaling rules (D-09) and build graceful shutdown
(D-21), but build nothing else for the later stages.
