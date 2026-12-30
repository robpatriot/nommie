# 49. A public environment's values are stored in the swarm

Status: accepted, on 2026-12-17; amended on 2026-12-20; amended on 2026-12-21; amended on 2026-12-26; amended on 2026-12-30

## Context
Public staging and production share one file of differences and differ only
in values: the site's name, DNS record, Google client and emails. The
repository is public, the name resolves to a home connection, and the
emails are personal data. A deploy from the deployer's container, or from
another machine, has no checkout to read them from, and a host may be an
external party's. The values are not secret: the same ones are in the
backend service's settings.

## Decision
- Each public environment's values are the swarm's config
  `nommie-<environment>_values`, stored and shown with the deployer's `values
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
- Every value must be written, with no fallback. An empty allowlist lets
  anyone sign up, so it is written as a choice.

## Alternatives rejected
- **Committing the values, or a file for each environment.** It publishes
  the link to a home connection and the emails, and separate files drift
  apart.
- **The emails in a secret.** Adding a player would mean replacing it, with
  the site down.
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
