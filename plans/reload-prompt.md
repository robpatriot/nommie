# Reload prompt for a page that still works

## Goal

An open page learns that a different page has been published and offers a
reload, which the person may put off. The page never reloads itself. This is
the everyday companion of the `CLIENT_TOO_OLD` refusal: there the old page
cannot go on, here it can.

To tell two pages apart, each built page carries a build id. The page also
sends its id with every call, and the backend's request log names it, so that
the builds still in use can be counted.

## Acceptance criteria

"The app" below is the whole app as `renderApp` starts it
(`web/src/test/renderApp.tsx`). "A wake-up" is `wake.fire()` of the fake
wake-ups. "Own id" is the build id the app was started with, and "published
id" is what the app's read of the published page answers. "The prompt" is the
element described under Binding. Ids in tests are any strings of 12
lower-case hex characters.

The build check, in the app:

1. Starting the app, signing in and opening the lobby make no read of the
   published id. No prompt shows.
2. A wake-up makes exactly one read. When the published id equals the own
   id, no prompt shows.
3. A wake-up whose read answers an id different from the own id shows the
   prompt: an element with `role="status"` holding the text of the message
   `update.message`, a button named by `update.reload` and a button named
   by `update.later`.
4. Pressing the prompt's reload button calls the app's `reload` once. In no
   other criterion here is `reload` ever called: the app never reloads by
   itself.
5. Pressing the prompt's later button removes the prompt. A later wake-up
   whose read answers the same published id shows no prompt. A wake-up after
   that whose read answers a third id, different from both, shows the prompt
   again.
6. With the prompt showing, a wake-up whose read answers the own id removes
   the prompt.
7. A read that answers `null`, or that rejects, changes nothing: with no
   prompt showing none appears, and a prompt already showing stays. It
   raises no toast and does not show the reconnecting indicator.
8. While a read has not yet answered, further wake-ups and reconnects start
   no second read. Once it has answered, the next wake-up starts one.
9. A stream that reconnects starts a read: with the app signed in at the
   lobby and no read made so far, after `dropStreams()` on the fake server
   and enough fake time for the retries, once the new streams have
   delivered their first messages at least one read has been made. With
   the read held unanswered (a `publishedBuild` whose promise never
   settles) exactly one has been made, by criterion 8, though two streams
   reconnected. Nothing else joins reconnects: with reads answered at
   once, each stream's reconnect may make its own.
10. A stream's first opening makes no read: navigating from the lobby to a
    game room, whose game stream then opens and delivers its first
    snapshot, makes none.
11. An app started with the own id `""` never reads, whatever wake-ups and
    reconnects happen, and never shows the prompt.
12. Once the session is `outdated` (a call answered `CLIENT_TOO_OLD`), a
    wake-up makes no read, and the reload screen shows with no prompt.
13. Signed out, a wake-up still reads, and the prompt shows over the sign-in
    page when the ids differ.

The header:

14. Every call and every stream the fake server receives carries the header
    `X-Nommie-Build` with the own id (`received[i].build`). An app started
    with the own id `""` sends no such header (`build` is `null`).

Reading an id out of a page, `buildIdOf(html)` in `web/src/api/build.ts`:

15. It returns the `content` of the `meta` element named `nommie-build`
    when that is exactly 12 lower-case hex characters, with the attributes
    in either order and single or double quotes. It returns `null` when the
    page has no such element, when its content is empty, of another length,
    or holds any other character, and for text that is not HTML at all (an
    empty string, a JSON body).

The backend:

16. `api.ClientBuild(h http.Header) (id string, sent bool)` returns the
    value of `X-Nommie-Build` and true when it is exactly 12 characters,
    each `0`-`9` or `a`-`f`. For a missing header, an empty one, 11 or 13
    characters, an upper-case hex letter or any other character it returns
    `""` and false.
17. The request log line (`cmd/server`, message `request`) has the
    attribute `build` with the id when `ClientBuild` reports one, beside
    `compatibility`, and has no `build` attribute otherwise.
18. No request is refused or answered differently for its `X-Nommie-Build`
    header: through the API's handler as the tests of `internal/api` build
    it (the helpers `internal/api/compatibility_test.go` uses), a `GetMe`
    with no session that sends the compatibility number is answered with
    the same HTTP status and the same error code whether it carries a
    well-formed `X-Nommie-Build`, a malformed one or none. The test sits
    in `internal/api`.

The build:

19. `scripts/check-prod-build` fails unless the production build's
    `index.html` names at least one file under `assets/` and carries a
    build id that is 12 lower-case hex characters and equals the id
    computed from that same `index.html` with the id taken out again.
20. `stampBuildId(html)` (see Binding): the same text gives the same
    result; two texts that differ in one character outside the id give
    different ids; the result differs from its input only in the `content`
    of the `nommie-build` element; a text with no `nommie-build` element
    with empty content throws.
21. On staging, `GET /` answers a page whose `nommie-build` element holds
    12 lower-case hex characters (a test in `internal/stagingcheck`, beside
    `TestRootServesTheApp`).

The messages:

22. `update.message`, `update.reload` and `update.later` exist in all five
    locale files; `web/src/i18n/messages.test.ts` already checks that the
    locales agree.

## Decisions

1. **The build id is a hash of the built page, not the commit. ADR.** It is
   the first 12 hex characters of the SHA-256 of the built `index.html`.
   That file names every entry file by a name that carries a hash of its
   contents, and each of those names its own imports the same way, so the
   id changes exactly when some file of the page changes. A release that
   changes only the backend publishes a page with the same id and prompts
   nobody.
   - Rejected: the commit the front end was built from. Every release has
     a new commit, so every deploy would prompt every open page, changed or
     not.
   - Rejected: the last commit that touched `web/`. It needs git history,
     which neither the image build nor CI's shallow checkout has.
2. **The id is carried in `index.html`, in a `meta` element, not built into
   the JavaScript. ADR (one record with decisions 1 and 3).** Built into
   the JavaScript it could not be a hash of the page that contains it, and
   had it been the commit it would have renamed the entry file at every
   release, so that every browser fetched it again.
3. **An open page reads the published id by fetching `/` itself. ADR (the
   same record).** The published `index.html` is one small file that Caddy
   already serves uncached, and it holds the id of exactly the page a
   reload would load. The publish step, its tests and the Caddyfile do not
   change.
   - Rejected: a separate small file written by the publish step. Two
     files cannot be replaced at one moment, so the id and the page could
     disagree, and it is a second file to publish and test.
   - Rejected: a header on the backend's answers. The question is about
     the front end, and a backend's answer would change back and forth
     during a deploy.
4. **The check runs when a stream reconnects and on a wake-up, and at no
   other time.** A wake-up is the tab becoming visible or the browser
   saying it is online, the same events that hurry a retry. No timer.
   - Known and accepted: a deploy publishes the page last, so the
     reconnect the deploy causes comes before the new page exists. A tab
     kept in front through a deploy, with no later reconnect, is prompted
     only at its next wake-up or reconnect. The old page works meanwhile,
     and the prompt is a courtesy. Do not add a timer without asking.
   - Rejected: a check every ten minutes while visible, and a second check
     two minutes after a reconnect. Both add traffic or a guess at a
     deploy's length to close a gap that costs nothing.
5. **"Differs", not "is newer".** After a rollback, pages loaded from the
   withdrawn build are prompted too, and ids need no order.
6. **A dismissal is remembered for that published id only, and only in
   memory.** A further, different page prompts again; a reload forgets it,
   and is the page asked for anyway.
7. **A failed read is silent.** It is retried by the next trigger, raises
   no toast and does not count as a connection for the reconnecting
   indicator: nothing the person is doing depends on it.
8. **The prompt sits in the toasts' corner and looks like a notice,** after
   the toasts and above the reconnecting indicator, and stays until it is
   dismissed, reloaded or withdrawn. It adds no new look.
9. **A development page has no id and never checks.** The dev server serves
   `index.html` with the element's content empty.
10. **The backend logs a well-formed id and ignores any other.** The id
    takes no part in any decision of the server; the compatibility number
    alone refuses a page.

## Affected

### Binding

- **`web/index.html`** has `<meta name="nommie-build" content="" />` in
  its head. Only a production build fills it.
- **The id** is 12 lower-case hex characters: the first 12 of the SHA-256,
  in hex, of the built `index.html` as UTF-8 with the element's content
  still empty. `stampBuildId(html: string): string` computes it and returns
  the page with it written in, and throws when the page has no
  `nommie-build` element with empty content, so that a build never
  publishes a page with no id. It is exported from a module under `web/`
  that both `web/vite.config.ts` and `scripts/check-prod-build` import.
- **The build** applies `stampBuildId` to the final `index.html`, the one
  that names the built files, in a production build only. Asset file names
  do not depend on the id.
- **`web/src/api/build.ts`** exports `BUILD_HEADER = "X-Nommie-Build"`,
  `buildIdOf(html: string): string | null` (criterion 15), and
  `readPublishedBuild(): Promise<string | null>`, which fetches `/` with
  `cache: "no-store"` and answers `buildIdOf` of the body, or `null` when
  the answer is not a success.
- **`createApp`'s options** gain `build: string`, the page's own id or
  `""`, and `publishedBuild?: () => Promise<string | null>`, which is
  `readPublishedBuild` unless given. `web/src/main.tsx` passes
  `buildIdOf(document.documentElement.outerHTML) ?? ""` or the same read
  from the document's `meta` element.
- **`createApi`'s options** gain `build: string`. Every call and stream
  carries `X-Nommie-Build` with it, and no such header when it is `""`.
  `signOut` and the sign-in link, which are plain HTTP, do not.
- **`Services`** gains `update`, with `get(): boolean` (whether the prompt
  shows), `subscribe`, and `later()`, which dismisses it.
- **The rules of the check** are criteria 1 to 13. The page keeps the
  latest id a read answered; a read that answers `null` or rejects leaves
  it as it was. The prompt shows when an id is kept, it differs from the
  own id and it is not the id last dismissed.
- **A reconnect** is a live stream's first message on any attempt after
  that stream's first (`startLiveStream`). Start-up's retries and a paged
  list's retries are not reconnects.
- **The prompt** renders inside `ToastRegion`, after the toasts and before
  `ConnectionIndicator`, with `role="status"`, the notice's style, the
  message and two buttons: reload, which calls `services.reload`, then
  later.
- **Messages,** en-GB, in a new group `update`:
  - `message`: "A fresh version of Nommie is ready ✨ Reload whenever it
    suits you."
  - `reload`: "Reload"
  - `later`: "Later"

  The other four locales say the same in the tone and the form of address
  of their file, with the emoji, and use for `reload` the word their
  `outdated.reload` uses.
- **`internal/api`** gains `BuildHeader = "X-Nommie-Build"` and
  `ClientBuild` (criterion 16), beside `ClientCompatibility` in
  `internal/api/compatibility.go` or a file next to it.
- **`cmd/server/handler.go`**: `logRequests` adds `build` (criterion 17).
- **Test helpers,** written by the implementation session before the test
  engineer runs:
  - `renderApp` takes `build?: string` (default `TEST_BUILD`, an exported
    constant of 12 hex characters) and `publishedBuild?: () =>
    Promise<string | null>` (default: resolves `TEST_BUILD`), and returns
    `publishedBuild` as a `vi.fn` mock, so a test counts the reads and
    changes the answer with `mockResolvedValue`.
  - `ReceivedCall` in `web/src/test/fakeServer.ts` gains `build: string |
    null`, the header as sent.
- **Must not change:** `deploy/publish`, `deploy/Caddyfile`, every
  Dockerfile, the compatibility number, the `outdated` screen and its
  rule that an outdated page makes no further call of the API.

### Suggested shape

- `web/src/build/buildId.ts`: `stampBuildId`, with `node:crypto`'s
  `createHash`. Written in erasable TypeScript only, so that Node 26 can
  import it from `scripts/check-prod-build`'s script as it is.
- `web/vite.config.ts`: a plugin `{ name: "nommie-build-id", apply:
  "build", transformIndexHtml: { order: "post", handler: stampBuildId } }`.
  A hook of order `post` is believed to receive the page after Vite has
  written the built files' names into it; criterion 19 is what shows it.
- `scripts/check-prod-build`: the build's output already in hand holds
  `index.html` as an asset (`fileName === "index.html"`, its text in
  `source`). Take the id with a regular expression, blank it, run
  `stampBuildId` on the result and compare. The script's opening comment
  then describes both checks.
- `web/src/live/update.ts`: `createUpdate({ own, read, wake, active })`
  returning `{ get, subscribe, later, check }`. `active` is a function
  that is false while the session is `outdated`. It holds `published`,
  `dismissed` and `reading`; `check()` returns at once when `own` is `""`,
  `!active()` or `reading`. It subscribes to `wake` itself.
- `LiveDeps` gains `reconnected: () => void`, which `createApp` points at
  the update's `check`. `startLiveStream` counts its attempts and calls it
  in the first-message callback of every attempt after the first. Tests
  that build a `LiveDeps` by hand pass a function that does nothing.
- `createApp` creates the update after the session, since `active` reads
  it, and before `live` is used; `live.reconnected` may call through a
  variable assigned later, as `onSignedOut` does with `session`.
- `web/src/toast/UpdatePrompt.tsx`, rendered by `ToastRegion`, reading
  `useServices().update` with `useSyncExternalStore`.
- `buildIdOf`: a regular expression over the text, so that it runs in a
  test's `node` environment with no DOM.
- Go: `ClientBuild` loops over the bytes as `ClientCompatibility` does.
  Its tests sit in `internal/api`; the log line's are in
  `cmd/server/handler_test.go`, which is package `main` and so written by
  the implementation session.

### Documents

- `docs/web-app.md`: "Starting the app" (the two options), "Calling the
  server" (the header), and a short section on the prompt and its rules,
  placed after "Who is signed in" or under "Toasts".
- `docs/live-state.md`: what a reconnect is and that it starts a check;
  the testing section's helpers.
- `docs/api.md`: the `X-Nommie-Build` header and the log line's `build`.
- `docs/staging.md`: only if it describes what `index.html` holds or what
  the staging check asserts.
- `docs/rewrite/decisions.md`, D-47 stage three: rewrite the bullets under
  "Tell an open page when a different one has been published", and the
  line "Each page also sends its build id", to say what decisions 1 to 4
  say. Until the ADR exists these are the record.
- `docs/setup/deployment-stream.md`, "Step 11": move this unit to "Built",
  and leave the two units that remain.
- `docs/setup/handover-to-claude-code.md`: the deployment track's status
  line.
- `docs/adr/`: one record for decisions 1 to 3, numbered after the last
  merge of `origin/main`.

## Open questions

None.

## Tasks

- [ ] `web/index.html`: the `meta` element.
- [ ] `stampBuildId`, the Vite plugin, and the check in
      `scripts/check-prod-build`.
- [ ] `web/src/api/build.ts`: the header's name, `buildIdOf`,
      `readPublishedBuild`.
- [ ] `createApi`: the `build` option and the header.
- [ ] The update store, the `reconnected` hook in `startLiveStream`, and
      their wiring in `createApp` and `main.tsx`; `Services.update`.
- [ ] The prompt component in `ToastRegion`, and the messages in all five
      locales.
- [ ] Test helpers: `renderApp`'s options and mock, `ReceivedCall.build`,
      and `reconnected` in every hand-built `LiveDeps`.
- [ ] Go: `BuildHeader`, `ClientBuild`, the log line.
- [ ] Tests by the test engineer from criteria 1 to 16, 18 and 20 to 22;
      tests of criterion 17 in `cmd/server` by the implementation session.
      Then plant faults, as `docs/testing.md` says.
- [ ] The staging test of criterion 21.
- [ ] The documents listed above, and the ADR.
- [ ] `scripts/test`, `scripts/lint`, a second `scripts/generate` that
      changes nothing, `scripts/vuln`, then the code review.

## Notes
