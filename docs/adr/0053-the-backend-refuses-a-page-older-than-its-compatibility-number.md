# 53. The backend refuses a page older than its compatibility number

Status: accepted, on 2026-12-18

## Context
A tab can stay open for days, and every deploy publishes a new page. The
comparison of the API's definitions with Buf keeps old pages working by
refusing breaking changes, but a project needs one way to make the rare
change that must break them, and without one the only way past the
comparison had been to remove it. The backend's image is built from `go.mod`,
`cmd` and `internal` alone, the front end's from `web` alone, and during a
rolling update two backend versions answer at once.

## Decision
The backend refuses a page older than its compatibility number, and that
number is the lint's only override.

- One whole number, in `proto/compatibility`, is written by
  `scripts/generate` into both builds as a generated constant: Go under
  `internal/gen/compatibility`, TypeScript in `web/src/gen/compatibility.ts`.
- The page sends it on every call and stream in the header
  `X-Nommie-Compatibility`. A call that sends a lower number, none, or a
  malformed one counts as lower and is refused with `CLIENT_TOO_OLD`, in the
  category of a rule refused (`failed_precondition`, logged at info), with
  the parameters `sent` and `required`.
- The interceptor checks after the rate limit and before the session. The
  sign-in endpoints and `GET /api/version` are plain HTTP and are not
  checked.
- The page shows a screen with a button to reload, and nothing else. It
  never reloads itself.
- `scripts/lint` compares the definitions with the base commit's: the merge
  base of `HEAD` and `origin/main` locally, the first parent in CI. A break
  fails unless the number is higher than the base's, and the number never
  goes down. The base's definitions are extracted with `git archive` into a
  folder for Buf.
- The deploy's last question to the site sends no number, and recognises a
  backend by the type of the API's error detail, `nommie.v1.ErrorDetail`,
  whichever refusal it is.

## Alternatives rejected
- A file embedded with `go:embed` and read by Vite's configuration: the
  front end's image would need a file from outside `web/`, Go would parse it
  at start-up, and TypeScript would need a global declared by hand.
- The number in the protobuf definitions, such as an enum: raising it would
  itself be a break in Buf's eyes.
- A runtime setting: the number states what a build can serve, so during a
  deploy each backend rightly enforces its own.
- A field in every request message: each new call could forget it.
- Refusing only a number that was sent and is too low: a build that
  stopped sending the header would quietly lose the protection.
- A category of its own for the code: one code does not warrant one.
- Reloading the page automatically: it loses what the person was reading or
  typing, and a fault that refused every page would loop.
- Comparing with the tip of `origin/main` locally: a branch behind `main`
  would report what `main` added since as deleted.
- Buf reading a git ref itself: CI's checkout is two commits deep.
- The deploy's question sending the number: the deployer's image would need
  the number copied in. Looking for `failed_precondition` instead: it ties
  the script to which refusal comes first.

## Consequences
- A breaking change is one edit and a run of `scripts/generate`, and it
  cannot leave one half behind: the same edit marks new pages compatible and
  makes the new backend refuse the old.
- Every caller of the API but the page, tests and tools included, sends the
  header. A tab open when the first refusing backend is deployed, built
  before the page knew the code, shows an error until reloaded.
- A raised number excuses every break in that change: what broke is for
  review. A change that keeps the API's shape and changes its meaning is seen
  by no check, and raises the number by judgement.
- Two pull requests that raise the number from the same value settle
  themselves: the second, once it has merged `main`, fails until raised
  again.
- Each request's log line names the number sent, so the pages a rise would
  refuse can be counted beforehand.
