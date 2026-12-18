# Refuse a page that is too old

## Goal

Give the project the one mechanism by which a change to the API may break
pages already loaded. A whole number, the compatibility number, is kept in
one file and built into both the page and the backend. Each page sends it
with every call of the API; a backend refuses a call whose number is lower
than its own with a new error code, `CLIENT_TOO_OLD`, and the page then
shows a screen that asks the person to reload.

The same unit puts the comparison of the API's definitions with `main`
back into `scripts/lint`. A change that breaks a loaded page fails the
lint unless the same change raises the number, so the number is the only
way past the check and the check is the reason the number ever moves.

This is the first unit of rolling updates. It builds no reload prompt for a
page that still works, no build id, and nothing about migrations.

## Acceptance criteria

The backend, shown by tests of `internal/api` through a served handler:

1. A unary call and a stream that send the server's own number in the
   header `X-Nommie-Compatibility` are served as they are today. So is one
   that sends a higher number.
2. A unary call and a stream that send a lower number, no header, an empty
   header, or a value that is not one to nine decimal digits and nothing
   else (`-1`, `1.0`, `+1`, `1a`, `1 2`, `one`, `1234567890`) are refused.
   Leading zeros are digits like any other: `007` is the number 7, and
   `0` is the number 0, well-formed and refused. Spaces around a value
   are not tested: Go's HTTP server removes them before any handler runs.
   When refused, the handler does not run. The answer is the one shape of error
   response: Connect code `failed_precondition`, and an `ErrorDetail` with
   code `ERROR_CODE_CLIENT_TOO_OLD`, the parameters `sent` and `required`,
   and the trace id.
   - `required` is the server's number in decimal.
   - `sent` is the number the server read, in decimal: `0` for a header
     that is missing or malformed.
3. A refused stream logs no "stream opened" line.
4. The refusal is logged once as "call failed", at level info, with the
   procedure and the code's name.
5. A caller over the rate limit is answered `ERROR_CODE_RATE_LIMITED`
   whatever number it sends.
6. A call with a lower or missing number and no session is answered
   `ERROR_CODE_CLIENT_TOO_OLD`, not `ERROR_CODE_UNAUTHENTICATED`.
7. `apierror.CategoryOf(ERROR_CODE_CLIENT_TOO_OLD)` is
   `apierror.RuleViolation`.
8. The sign-in endpoints under `/api/auth/` and `GET /api/version` answer
   as today with no header.

The request log, shown by tests in `cmd/server`:

9. The "request" line of a request that sent a well-formed number, as
   criterion 2 defines one, carries the attribute `compatibility` with
   that number, as a number: 7 for `007`, 0 for `0`. The line of any
   other request has no such attribute.

The page, shown by front-end tests against the fake server:

10. Every unary call and every stream the app makes carries the header
    `X-Nommie-Compatibility`, whose value is the page's number in decimal.
11. When any call or stream fails with `CLIENT_TOO_OLD`, the app shows the
    reload screen and nothing else: no header bar, no page, no sign-in
    view, no toast. This holds when it is the first call at start-up
    (`GetMe`), when it is an action made from a page, and when it is a
    stream failing as it opens.
12. Once the reload screen is shown, the app makes no further call. With
    the fake clock advanced past the back-off's cap and a wake-up
    delivered, the fake server has received nothing more: no stream
    reopens and no paged list retries.
13. The screen stays. A later `UNAUTHENTICATED`, or any other outcome of a
    call that was already in flight, does not replace it.
14. The screen has a heading, one paragraph and one button. Pressing the
    button calls the reload function the app was given, once. The app
    never calls it otherwise.
15. Every locale has the message for `CLIENT_TOO_OLD` and the three texts
    of the screen (the existing tests of the message files show this).

The check, shown by tests of `scripts/check-api-breaks` in a temporary git
repository, with a stand-in `buf` on `PATH` that exits as each case needs:

16. Buf finds no break: the check exits 0, whether or not the number rose.
17. Buf finds a break (exit 100) and the number equals the base's: the
    check exits 1 and its output names `proto/compatibility` and
    `scripts/generate`.
18. Buf finds a break and the number is higher than the base's: exits 0.
19. The number is lower than the base's: exits 1, break or none.
20. The base has no `proto/compatibility`: its number counts as 0.
21. Buf fails any other way (an exit other than 0 and 100): the check
    exits non-zero even when the number rose.
22. The stand-in is handed a folder holding the base commit's `proto/`
    and `buf.yaml`, not the working tree's: a file the test changed since
    the base has the base's content there.
23. With no base named and no `origin/main`, the check exits non-zero and
    says to fetch.
24. With no base named, the base is the merge base of `HEAD` and
    `origin/main`: a commit on `origin/main` made after the branch left
    it is not compared with.
25. `proto/compatibility` that does not hold one whole number of one to
    nine digits, with no leading zero, fails the check.

The deploy's question to the site, shown by a test of `deploy/ask-site` in
`internal/deployscripts` against a server on loopback (the script has no
test of its own yet):

26. Against a server whose page holds `<div id="root">` and whose `GetMe`
    answers a body holding `"type":"nommie.v1.ErrorDetail"`, with a code
    other than `unauthenticated`, `ask-site http://127.0.0.1:<port>`
    exits 0, and the `GetMe` request it sent has no
    `X-Nommie-Compatibility` header. The case of a site that never
    answers is not tested: the script waits 180 seconds for one.

Named checks:

27. `scripts/test e2e` passes: its deploys end with `ask-site` asking a
    real backend.
28. `scripts/lint` fails on a working tree that renames a field in
    `proto/nommie/v1/` and leaves the number alone, and passes once
    `proto/compatibility` is raised and `scripts/generate` has run.
29. After `proto/compatibility` is edited, `scripts/generate --check`
    fails until `scripts/generate` has run and the result is committed.

## Decisions

1. **One number in one file, copied into both builds by
   `scripts/generate`.** (ADR, with 2 to 8 as one record.)
   `proto/compatibility` holds the number and a newline, and nothing else.
   `scripts/generate` writes it as a Go constant under `internal/gen` and
   a TypeScript constant under `web/src/gen`, both committed like the rest
   of the generated code. Its first value is 1.
   - Why: the backend's image is built from `go.mod`, `cmd` and
     `internal` alone, and the front end's from `web` alone. Both already
     receive the generated folders, and `scripts/generate --check` in CI
     already fails when a generated folder is out of date. One plain file
     is also what the check reads from the base commit with `git show`.
   - Rejected: a file embedded in Go with `go:embed` and read by Vite's
     configuration. It needs the front end's image to copy a file from
     outside `web/`, parsing at start-up in Go, and a global declared by
     hand for TypeScript.
   - Rejected: a value in the protobuf definitions, such as an enum.
     Raising it would itself be a break in Buf's eyes.
   - Rejected: a runtime setting. The number states what a build can
     serve, so during a deploy each backend rightly enforces its own.

2. **The page sends the number in a request header,
   `X-Nommie-Compatibility`.** Why: one place adds it to every call and
   stream, beside the trace id, and no request message changes. Rejected:
   a field in every request message, which each new call could forget.

3. **A call with no number, or a malformed one, counts as number 0 and is
   refused.** Why: a build of the page that stopped sending the header
   fails every test at once, where accepting silence would quietly lose
   the protection. Rejected: refusing only a number that was sent and is
   too low. The cost accepted: every test and tool that calls the API
   sends the header, and a tab open on staging when this unit is deployed
   shows an error until reloaded, since its page does not know the code.

4. **The check comes after the rate limit and before the session.** Why:
   a refusal for the rate limit costs least and must stay first. A page
   that is too old must reload whether or not anyone is signed in, and
   `UNAUTHENTICATED` would send it to sign in first, only to be refused
   after. The sign-in endpoints are plain HTTP, outside the API's calls,
   and are not checked: a redirect from the identity provider can carry
   no header of the page's.

5. **`CLIENT_TOO_OLD` belongs to the category `RuleViolation`,** which
   the transport sends as `failed_precondition` and the log records at
   info. Why: the site refuses the action as things stand, and nothing is
   at fault. Rejected: a category of its own, for one code.

6. **The page never reloads itself.** The screen has a button, and the
   person presses it. Why: nobody loses what they were reading or typing
   without choosing to, and a fault that refused every page could not
   become a loop of reloads.

7. **The comparison with `main` returns to `scripts/lint` now, and a
   raised number is its only override.** The lint compares the
   definitions with the base commit's, with the rules already in
   `buf.yaml`. A break fails unless `proto/compatibility` is higher than
   at the base. The number may never go down.
   - Why now and not at go-live: without the number the only way past the
     check was to remove it, which is what happened. With it, a breaking
     change is one edit, and the whole chain is used before production
     depends on it.
   - The base is the merge base of `HEAD` and `origin/main` locally, and
     `HEAD^1` in CI: there the commit under test is a pull request's
     merge with `main`, or on `main` the squashed commit, and its first
     parent is already fetched. Comparing with the tip of `origin/main`
     locally was rejected: a branch behind `main` would report whatever
     `main` had added since as deleted.
   - The base's definitions are extracted with `git archive` into a
     temporary folder and Buf compares with that folder. Buf's own
     reading of a git ref was rejected: CI's checkout is two commits
     deep, and the folder works whatever the depth.
   - Two pull requests that each raise the number from the same value
     settle themselves: the second, once it has merged `main`, holds a
     break and a number equal to the base's, and fails until raised
     again.
   - A raised number excuses every break in that change. What broke is
     for review.

8. **The deploy's question to the site sends no number and recognises a
   backend by the API's own error.** `deploy/ask-site` asks a signed-out
   `GetMe` as the last step of every deploy, and today looks for the
   Connect code `unauthenticated` in the answer. With decisions 3 and 4
   that call is refused as too old first. The script goes on sending no
   number, and looks for the type of the error's detail,
   `nommie.v1.ErrorDetail`, which only a backend writes.
   - Why: the question is whether a backend answered and not Caddy's
     page, and any refusal of the API's own shows that. The script needs
     no number in the deployer's image, and never changes when the number
     rises.
   - Rejected: sending the number. The deployer's image holds only
     listed files of `deploy/`, so the number would have to be copied in
     or written a second time.
   - Rejected: looking for the code `failed_precondition`. It ties the
     script to which refusal comes first.

9. **The request log carries the number; the build id waits.** Each
   "request" line names the number sent, so that the pages a rise would
   refuse can be counted beforehand. The build id is added to the same
   line by the unit that creates it, the reload prompt.

## Affected

### Binding

- `proto/compatibility`: new. The text `1` and a newline.
- `proto/nommie/v1/error.proto`: `ERROR_CODE_CLIENT_TOO_OLD = 30`, with a
  comment in the manner of the others that names its parameters, `sent`
  and `required`.
- `scripts/generate`: also writes the two constants from
  `proto/compatibility`, after the generators have run, and fails if the
  file does not hold one whole number of one to nine digits with no
  leading zero. `--check` covers them because they are inside the
  generated folders.
- Generated, never edited by hand: a Go package under `internal/gen`
  exporting the number as an untyped constant, and
  `web/src/gen/compatibility.ts` exporting it as a number. The Go file
  passes the lint, which reads generated files too.
- `internal/api`: the header's name as an exported constant; an exported
  function that reads a request's number from its headers, 0 when missing
  or malformed (criterion 2); the check in the interceptor's admission,
  in the order of decision 4.
- `internal/apierror`: the new code's category.
- `cmd/server/handler.go`: `logRequests` adds `compatibility`
  (criterion 9), using the function of `internal/api`.
- `web/src/api/client.ts`: sends the header on every unary call and
  stream; `ApiOptions` gains a callback for "too old", called from the
  same place as `onSignedOut` and nowhere else.
- The app: the reload screen and the state behind it, with criteria 11 to
  14. `AppOptions` gains an optional reload function, the browser's
  `location.reload()` unless a test gives one.
- The texts, in `web/src/i18n/messages/`. English is as written here;
  the others may be corrected by the implementer only for grammar:

  | Key | en-GB |
  |---|---|
  | `errors.CLIENT_TOO_OLD` | This page is out of date. Reload it to carry on. |
  | `outdated.title` | Time for a fresh page ✨ |
  | `outdated.body` | Nommie has been updated, and this page is too old to keep up. Reload to carry on. Your games are safe. |
  | `outdated.reload` | Reload |

  | Key | de-DE |
  |---|---|
  | `errors.CLIENT_TOO_OLD` | Diese Seite ist veraltet. Lade sie neu, um weiterzumachen. |
  | `outdated.title` | Zeit für eine frische Seite ✨ |
  | `outdated.body` | Nommie wurde aktualisiert, und diese Seite ist zu alt, um mitzuhalten. Lade sie neu, um weiterzumachen. Deine Spiele sind sicher. |
  | `outdated.reload` | Neu laden |

  | Key | es-ES |
  |---|---|
  | `errors.CLIENT_TOO_OLD` | Esta página está desactualizada. Recárgala para continuar. |
  | `outdated.title` | Hora de una página nueva ✨ |
  | `outdated.body` | Nommie se ha actualizado y esta página es demasiado antigua para seguirle el ritmo. Recárgala para continuar. Tus partidas están a salvo. |
  | `outdated.reload` | Recargar |

  | Key | fr-FR |
  |---|---|
  | `errors.CLIENT_TOO_OLD` | Cette page n’est plus à jour. Rechargez-la pour continuer. |
  | `outdated.title` | Place à une page toute neuve ✨ |
  | `outdated.body` | Nommie a été mis à jour, et cette page est trop ancienne pour suivre. Rechargez-la pour continuer. Vos parties sont en sécurité. |
  | `outdated.reload` | Recharger |

  | Key | it-IT |
  |---|---|
  | `errors.CLIENT_TOO_OLD` | Questa pagina non è aggiornata. Ricaricala per continuare. |
  | `outdated.title` | È ora di una pagina nuova ✨ |
  | `outdated.body` | Nommie è stato aggiornato e questa pagina è troppo vecchia per stare al passo. Ricaricala per continuare. Le tue partite sono al sicuro. |
  | `outdated.reload` | Ricarica |

  Apostrophes are the curved one, as a test of the message files
  requires.
- `scripts/check-api-breaks [BASE]`: new, with criteria 16 to 25. It reads
  the number from the working tree and from `BASE` with `git show`, and
  prints Buf's findings whenever there are any, allowed or not.
- `scripts/lint`: runs `scripts/check-api-breaks` after `buf lint`,
  passing the environment variable `API_BASE` as the base when it is set.
- `.github/workflows/ci.yml`: the lint job's `scripts/lint` step sets
  `API_BASE: HEAD^1`. `fetch-depth` stays 2, and its comment says that
  the lint compares with the first parent too.
- `deploy/ask-site`: decision 8 and criteria 26 and 27. Its comment says
  why the answer shows a backend. `docs/staging.md` describes this step
  under the order of a deploy ("the page and a signed-out `GetMe`") and
  is corrected: the call sends no number, and is known to come from a
  backend by the API's own error, whichever it is.
- Every other existing caller of the API that is not the page sends the
  server's number: the test clients of `internal/api`, and the requests
  the staging check builds by hand in `internal/stagingcheck`
  (`getMe` in `helpers_test.go`, the `WatchUser` request in
  `signin_test.go`). No test is weakened to pass: none builds an
  interceptor that skips the check.
- Must not change: the rules in `buf.yaml`; the order of the rate limit
  before everything; the shape of an error response; what a page does on
  `UNAUTHENTICATED`; `/api/version` and the health checks.
- Documents, in the same change:
  - `docs/api.md`: the header and the number under "Definitions and
    transport", with how to raise it (edit `proto/compatibility`, run
    `scripts/generate`) and when (a change the lint reports as breaking,
    or one that keeps the API's shape and changes its meaning); that the
    lint compares the definitions with the base; the new code under
    "Errors"; the refusal's place under "Who may call".
  - `docs/web-app.md`: the header under "Calling the server", "too old"
    handled in one place beside "signed out", and the screen.
  - `docs/live-state.md`: `CLIENT_TOO_OLD` among the failures that end a
    stream for good, if the final states are listed there.
  - `docs/rewrite/decisions.md`: D-46's list of checks still to add loses
    the comparison, now built; the "Not yet built" line that names
    `CLIENT_TOO_OLD` and the reload screen goes; D-47's stage three says
    that a call with no number is refused, and that the comparison runs
    from this unit, not from go-live.
  - `docs/setup/deployment-stream.md`: under step 11, the present state
    and what comes next (the units still to build are the reload prompt
    with the build id, the check of the removal rule with O-37, and the
    proof on public staging; O-32 and `failure_action: rollback` stay
    open points; the dump before a removing migration moves to step 12's
    go-live points). Step 12's paragraph on restoring the comparison at
    go-live is deleted.
  - `docs/setup/handover-to-claude-code.md`: the deployment track's
    status line only.
  - A record in `docs/adr/` for decisions 1 to 8, as one decision: the
    backend refuses a page older than its compatibility number, and the
    number is the lint's only override. Decision 8 is part of it.

### Suggested shape

None of this has been compiled or run.

- **The generated constants.** At the end of `scripts/generate`, after
  `buf generate`:

  ```bash
  number=$(cat proto/compatibility)
  case $number in
    "" | 0* | *[!0-9]* | ??????????*) echo "proto/compatibility must hold one whole number" >&2; exit 1 ;;
  esac
  mkdir -p internal/gen/compatibility
  cat > internal/gen/compatibility/compatibility.go <<EOF
  // Code generated by scripts/generate from proto/compatibility. DO NOT EDIT.

  // Package compatibility holds the compatibility number this build was
  // made with: the lowest number a page may send and still be served.
  package compatibility

  // Number is this build's compatibility number.
  const Number = $number
  EOF
  cat > web/src/gen/compatibility.ts <<EOF
  // Code generated by scripts/generate from proto/compatibility. DO NOT EDIT.

  /** The compatibility number this build was made with. */
  export const COMPATIBILITY = $number;
  EOF
  ```

  `web/src/gen` is already ignored by ESLint and Prettier.

- **`internal/api/compatibility.go`.**

  ```go
  // CompatibilityHeader is the request header in which a page sends the
  // compatibility number it was built with.
  const CompatibilityHeader = "X-Nommie-Compatibility"

  // ClientCompatibility returns the number a request sent, and whether it
  // sent a well-formed one. A request that sent none counts as number 0.
  func ClientCompatibility(h http.Header) (number int, sent bool)
  ```

  One to nine digits and nothing else, read with `strconv.Atoi` after the
  characters are checked, so that no value overflows.

- **The interceptor.** `guard` takes the request's headers: `req.Header()`
  in `WrapUnary`, `conn.RequestHeader()` in `WrapStreamingHandler`.
  `admit` takes them too and, between the rate limit and `auth.UserFrom`:

  ```go
  if sent, _ := ClientCompatibility(header); sent < compatibility.Number {
      return apierror.New(nommiev1.ErrorCode_ERROR_CODE_CLIENT_TOO_OLD,
          "sent", strconv.Itoa(sent), "required", strconv.Itoa(compatibility.Number))
  }
  ```

  The tests need no way to set the server's number: 0 and no header are
  lower than 1, and `compatibility.Number + 1` is higher.

- **The Go test clients.** A helper in `internal/api/helpers_test.go`
  that gives a client the header, such as a `connect.ClientOption` with
  an interceptor that sets it on unary and streaming requests, passed
  where each generated client is built, and the header added inside
  `callUnary` and `callStream` unless the test's own headers name it.
  These helpers are the implementation session's to write.

- **The page.**
  - `web/src/api/compatibility.ts`: `COMPATIBILITY_HEADER`. In
    `client.ts`, `withTraceId` becomes the one function that sets both
    headers.
  - The state: a fifth status of `SessionState`, `{ status: "outdated" }`,
    set by a new `session.outdated()` that `createApp` passes as the
    client's callback. It is final: `load`, `signedOut` and `setUser` do
    nothing once it is set. `session.load` runs its `catch` after the
    client's callback has already fired, so without that guard it would
    replace the state with "failed".
  - The subscription in `createApp` already closes the user stream when
    the status is not "signedIn", and `Root` stops rendering the pages,
    which close their own streams as they unmount.
  - `web/src/app/Outdated.tsx`, shown by `Root` for the new status, in
    the manner of `StartFailed.tsx`: `styles.page`, `styles.title`, a
    paragraph and a `controls.button`. `App` leaves out `ToastRegion`
    while the status is "outdated".
  - `CLIENT_TOO_OLD` beside `UNAUTHENTICATED` wherever a retry stops:
    `isFinal` in `liveGame.ts`, `liveLobby.ts` and `liveUser.ts`, and the
    early return in `retried.ts`. One exported predicate for the two
    codes would keep the four places in step.
  - `web/src/test/fakeServer.ts`: `ReceivedCall` gains the header's value
    beside `traceId`, for criterion 10. This helper is the implementation
    session's to write.

- **`scripts/check-api-breaks`.**

  ```bash
  base=${1:-}
  if [ -z "$base" ]; then
    git rev-parse --verify --quiet origin/main >/dev/null || { echo "origin/main is needed to compare the API definitions with; fetch it." >&2; exit 1; }
    base=$(git merge-base HEAD origin/main)
  fi
  now=$(cat proto/compatibility)            # validated as in scripts/generate
  before=$(git show "$base:proto/compatibility" 2>/dev/null || echo 0)
  [ "$now" -ge "$before" ] || { echo "the compatibility number never goes down" >&2; exit 1; }
  tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
  git archive "$base" proto buf.yaml | tar -x -C "$tmp"
  status=0; buf breaking --against "$tmp" || status=$?
  case $status in
    0) exit 0 ;;
    100) [ "$now" -gt "$before" ] && { echo "allowed: the compatibility number rose from $before to $now" >&2; exit 0; }
         echo "…raise proto/compatibility and run scripts/generate, or keep the change compatible" >&2; exit 1 ;;
    *) exit "$status" ;;
  esac
  ```

  Buf 1.66.1 exits 100 when it reports findings; confirm that with the
  real program before relying on it (the tasks). A base that predates
  `proto/` cannot occur. `git archive HEAD^ proto buf.yaml` followed by
  `buf breaking --against <folder>` was tried on this repository and
  works.

- **Its tests** in `internal/deployscripts`, which already tests scripts
  of `scripts/` with `installFromScripts` and stand-in programs on
  `PATH`. The stand-in `buf` records its arguments, copies or lists the
  folder it is given, and exits with the code a file names.

## Open questions

None.

## Tasks

- [ ] Add `proto/compatibility` and the new error code; extend
      `scripts/generate`; run it.
- [ ] Backend: the header, the reading function, the check in the
      interceptor, the code's category.
- [ ] Backend: `compatibility` on the request log line, with its tests
      in `cmd/server`.
- [ ] Give the header to the Go test clients' helpers and to the staging
      check's requests.
- [ ] Page: the header on every call, the callback, the final state, the
      screen, the retries that stop, the texts in five locales, the fake
      server's record of the header.
- [ ] `scripts/check-api-breaks`, its call from `scripts/lint`, and
      `API_BASE` in the lint job.
- [ ] Confirm with the real Buf: rename a field in a definition and run
      `scripts/lint` (fails, exit 100 from Buf); raise the number and run
      `scripts/generate` (passes); put both back.
- [ ] Tests from the acceptance criteria, by the test engineer; then
      planted faults, as `docs/testing.md` says.
- [ ] Documents and the record in `docs/adr/`.
- [ ] `deploy/ask-site`, its test and `docs/staging.md`.
- [ ] `scripts/test`, then `scripts/test e2e`: `deploy/` changed, and the
      staging check's own requests changed, which nothing else compiles.
      A deploy that passes there shows `ask-site` against a real backend.
- [ ] Code review; `scripts/generate` twice, the second changing nothing;
      `scripts/vuln`.

## Notes
