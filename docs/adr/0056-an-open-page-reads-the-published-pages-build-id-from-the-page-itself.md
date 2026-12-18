# 56. An open page reads the published page's build id from the page itself

Status: accepted, on 2026-12-18

## Context
A tab can stay open for days, across many deploys. When the page it holds
still works, it should offer a reload, never force one, and only when the
page a reload would load is in fact different. To tell two pages apart each
needs an id, and an open page needs a way to learn the published one. The
front end's image is built from `web` alone, CI's checkout is shallow, and
the publish step replaces `index.html` last, by a rename, after every file
it names is in place.

## Decision
The build id is a hash of the built page, carried in the page, and an open
page reads the published one by fetching the page.

- The id is the first 12 hex characters of the SHA-256 of the built
  `index.html`, with the id's own place empty. The page names every entry
  file by a hash of its contents, and each of those names its imports the
  same way, so the id changes exactly when some file of the page changes.
- A production build writes it into `index.html`, in
  `<meta name="nommie-build" content="…">`, at the end of the build, once
  the page is finished: Vite's own HTML hooks run before it fills in the
  names of files the page links to directly. `scripts/check-prod-build`
  fails unless the built page carries the id of itself. A development page has the element empty, and never checks.
- An open page fetches `/`, uncached, and reads the id from it, when a
  stream reconnects and on a wake-up (the tab becoming visible, or the
  browser coming online). A different id, not a newer one, offers a reload,
  which the person may put off for that id.
- Each call also sends the page's id, in `X-Nommie-Build`. The backend logs
  a well-formed id on the request's line and decides nothing by it.

## Alternatives rejected
- The commit the front end was built from: every release has one, so every
  deploy would prompt every open page, changed or not.
- The last commit that touched `web/`: it needs git history, which neither
  the image build nor CI's shallow checkout has.
- The id built into the JavaScript: it could not then be a hash of the page
  that holds it, and had it been the commit, it would have renamed the entry
  file at every release, so that every browser fetched it again.
- A small file written by the publish step beside `index.html`: two files
  cannot be replaced at one moment, so the id and the page could disagree,
  and it is a second file to publish and test.
- A header on the backend's answers: the question is about the front end,
  and during a deploy a backend's answer would change back and forth.
- A check on a timer while the tab is visible, or a second one some minutes
  after a reconnect: both add traffic, or a guess at a deploy's length, to
  close a gap that costs nothing.

## Consequences
- A release that changes only the backend prompts nobody; one that changes
  the page prompts every open tab at its next wake-up or reconnect.
- The publish step, Caddy's configuration and the images need nothing new:
  the page is already served uncached.
- A deploy publishes the page last, so the reconnect the deploy causes comes
  before the new page exists. A tab kept in front through a deploy is
  prompted only at its next wake-up or reconnect.
- After a rollback, pages loaded from the withdrawn build are prompted too.
- A plugin that changed `index.html` after the id was written would leave a
  wrong id; the build check reports it.
- The request log counts the builds still in use, beside the compatibility
  numbers they send.
