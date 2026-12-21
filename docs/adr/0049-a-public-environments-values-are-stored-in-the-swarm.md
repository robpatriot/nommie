# 49. A public environment's values are stored in the swarm

Status: accepted, on 2026-12-17; amended on 2026-12-20; amended on 2026-12-21

## Context
A public environment's values, its site's name, DNS record, Google client
and emails, were in `deploy/<environment>.env` in a checkout on the host
(ADR 42). A deploy from the deployer's container, or from another machine,
has no such checkout, and a host may be an external party's. The values
are not secret: the same ones are in the backend service's settings.

## Decision
- Each public environment's values are the swarm's config
  `nommie-<environment>_values`, stored and shown with `deploy/scripts/values
  <environment> set|show`. Every way of deploying reads the one copy
  through Docker. There is no fallback to a file.
- The file stored has the form of `deploy/public.env.example`: lines of
  `NAME=value`, blank lines and comments. `set` refuses, naming every
  fault, a variable that is missing, unknown or wrongly empty, a line of
  another form, and a value holding a quote or a carriage return, so that a
  file written for the shell cannot change its meaning unnoticed.
- A value is taken literally, never run: a deploy reads it line by line
  and sets only the variables the example lists, after unsetting every
  `SITE_` variable of its own environment.
- `public.env.example`, its variables, and the rule that only the allowlist
  may be empty are as before.

## Alternatives rejected
- **A file on the host.** Each run would have to mount it, a deploy from
  elsewhere would have to fetch it, and it needs a place on a host that may
  be an external party's.
- **A swarm secret.** A secret cannot be read back from outside a service,
  and these values are not secret.
- **Sourcing the file.** A value would be run as shell, and a `$` or quote
  would change it.

## Consequences
- A host needs no file: the values are stored once, and a copy kept with
  the credentials, off the host.
- Changing a value is `show` to a file, an edit, `set`, and a deploy.
- A version older than this has scripts that read the file. It has no
  deployer, and cannot be deployed.
