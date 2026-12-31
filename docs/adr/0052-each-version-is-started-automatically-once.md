# 52. Each version is started automatically once

Status: accepted, on 2026-12-18; amended on 2026-12-21; amended on 2026-12-23; amended on 2026-12-30;
amended on 2026-12-31

## Context
A version whose automatic deploy failed must not be tried again by the
next look of the poller. The poller is restarted and replaced, so it
cannot remember. After a failed update the backend service already names
the new image, so the service does not show the failure either. And the
poller that starts a deploy is of another commit than the deployer it
starts, older or newer.

## Decision
- Before the poller starts a version's deploy it records the version in the
  swarm, as the config `nommie-<environment>_automatic-deploy`, one line,
  `<UTC time> <version>`, replacing the record before. It never starts the
  version the record names.
- It records only once the lock is free, the version's deployer image is
  pulled and the deploy's container is created, so that a fault that is not
  the version's does not use it up. Just before it creates the container it
  reads the hold and the lock once more, since a pull and a check may have
  taken minutes: a deploy by a person that began meanwhile would refuse the
  version's, which would use it up, or be replaced by it.
- When the record cannot be written, the container is removed, nothing starts
  and the record before is kept or put back. When the container then fails to
  start and is still only created, it never ran: it is removed, the record
  before is put back, and the next look tries again. The record before is what
  remembers a version that failed, so it is never only removed. A fault once
  the deploy runs, such as the registry failing while the other images are
  pulled, uses the version up.
- One record, the last, is enough: the poller considers only versions above
  the one it names. Versions above it that a deploy would refuse (record 68)
  are passed over, not recorded, and considered again.
- The deploy's container is kept, labelled with its version, until the next
  automatic deploy removes it, for its exit code and log;
  the deployer's `status` reads it.

## Alternatives rejected
- **Recording only failures,** by an exit code of the deploy script that
  says nothing was changed. A contract every later version must keep, and
  lost when the poller dies mid-deploy.
- **Reading success from the backend service's image.** Wrong after a
  paused update, which leaves the new image named.
- **The lock held over the start.** The deploy started takes the same lock, and
  could be refused by it.
- **The kept container as the record.** A `docker container prune` would
  let a failed version start again.

## Consequences
- A newer version is started; a person deploys the failed version by hand,
  which holds the environment, and lifts the hold once the site is right.
- After a deploy by hand of an older version and `resume`, the recorded
  version is not started again: the site stays where a person put it until
  a newer version is tagged.
- A deploy by a person that begins between that last reading and the start is
  still not seen: a moment, and not the minutes before it.
- The record survives a poller or a host that dies mid-deploy, and no
  version's poller has to agree with another version's deployer on what
  failure means.
