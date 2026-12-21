# 42. A public environment's values are in a file git ignores

Status: superseded by 49, on 2026-12-17; amended on 2026-12-21

## Context
Public staging and production share one file of differences,
`deploy/stack.public.yaml`, and differ only in values: the site's name, its
DNS zone and label, the Google client's id, the admin's email and the
allowlist. The repository is public. The site's name resolves to a home
connection, and the emails are personal data. `just` loads `.env` into
every recipe, so a variable that development sets could reach a stack if a
deploy read it from the environment.

## Decision
- Each public environment's values are in `deploy/<environment>.env`, which
  git ignores. `deploy/public.env.example`, committed, lists every value
  with made-up ones; the check of the environments renders it.
- `deploy/scripts/deploy` finds the files by one rule: `local` uses
  `stack.local.yaml` and no values; any other name uses
  `stack.public.yaml` with `<name>.env`, and is refused without it.
- The values have names of their own, beginning `SITE_`. The script unsets
  every such variable before it reads the file, so a value comes from the
  file or not at all.
- Every value must be set, with no fallback. The allowlist alone may be
  empty, and must still be written, since empty lets anyone sign up.

## Alternatives rejected
- **Committing the values, or the name alone.** It publishes the link to a
  home connection and the emails, and committing the name alone needs two
  files for each environment.
- **The emails in the secret store.** Adding a player would mean replacing
  a secret, with the site down.
- **A committed file for each environment.** Public staging and production
  would drift apart, and production would rename or copy staging's.

## Consequences
- Production starts with `production.env` in `deploy/` and its secrets, and no
  change to a committed file.
- The real values have no history. A copy is kept off the machine with the
  credentials.
- A fault in a values file is found before a deploy changes anything: the
  script renders every stack first.
