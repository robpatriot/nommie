# End a session's streams with the session, and sign out everywhere else

## Goal

A session is looked up when a stream opens and never again, so a stream
goes on after its session has ended. This unit ends every stream of a
session soon after the session ends, and gives a person a way to end all of
their other sessions at once: "Sign out everywhere else", on the settings
page. The browser it is pressed in stays signed in, by a new session, so
that a copy of its old cookie is signed out too.

To do so each server process keeps one list of its open streams. The limits
on open streams are counted from that list too, in place of the two counters
they have now.

Words used below: a **process** is one running backend. A session has
**ended** when its row is gone, or by the rule `auth.Authenticate` applies: 14
days since its last recorded use, or 90 days since it began. The **list** is
the list of open streams a process holds.

## Acceptance criteria

### Streams end with their session

1. When a person signs out (`POST /api/auth/sign-out`), every open stream of
   that session, of all three kinds (`WatchGame`, `WatchUser`, `WatchLobby`),
   ends without waiting for a timed check, whichever process holds it.
2. A stream of another session goes on, whether that session is the same
   person's or someone else's.
3. A stream ended so ends cleanly: the caller receives the end of the stream
   and no error. A new stream opened with the same cookie is refused with
   `UNAUTHENTICATED`.
4. A sign-in that replaces the browser's earlier session ends that session's
   streams in the same way.
5. With no announcement at all, a stream whose session has ended, by its row
   being deleted, by 14 days unused or by 90 days of age, is ended at the
   next timed check. Timed checks are five minutes apart.
6. When a process's listening connection to Postgres is made again after
   being lost, the process checks every session on its list at once.
7. A session that ends after a stream's request was authenticated and before
   the stream was on the list still has that stream ended, without waiting
   for a timed check.
8. A check that fails, or gets no answer within three seconds, ends no
   stream. The sessions it was for are checked again ten seconds later, and
   so on until a check succeeds.
9. A timed check makes one query however many streams and sessions the
   process holds, and none when it holds no stream.
10. A stream ended with its session is logged once, at info level, with the
    message `stream ended with its session` and the attribute `procedure`,
    as `stream opened` has. The line holds no token and no hash of one. It is not logged
    as failed or as cancelled.
11. A check never records a session as used.

### The limits on open streams are unchanged

12. One user may have 20 streams open and one network address 100 in each
    process, and the refusal over either is as `docs/api.md`, "Open
    streams", says. The assertions of the existing tests in
    `internal/api/openstreams_integration_test.go` and
    `internal/api/streamlimits_test.go` pass unedited; only the lines that
    build the handler or the interceptor may change.
13. A stream's places under both limits are free once it has ended,
    whatever ended it, its session's end included.

### Signing out everywhere else, on the server

14. `POST /api/auth/renew-session` begins a new session for the person whose
    session cookie it carries, sets the session cookie to it and answers
    204. The new session ends at the same instant as the old one would at
    the latest (the 90 days), and the cookie lasts until then. The old
    session goes on working.
15. `POST /api/auth/sign-out-elsewhere` deletes every session of the person
    whose session cookie it carries but that one, and answers 204. It leaves
    the cookie alone. Other people's sessions stay.
16. The streams of the sessions it deleted end as in criteria 1 and 3. Those
    of the session it kept go on.
17. After the two calls in that order from one browser, the cookie the
    browser held before them is signed out, and the one it holds works.
18. Either, with no session or one that has ended, answers 401 and changes
    nothing.
19. Either, when the session cannot be looked up or the database's work
    fails, answers 503, sets no cookie and changes nothing.
20. A request to either from another site is refused with 403, and each
    counts against the sign-in endpoints' rate limit, as sign-out does.

### Signing out everywhere else, in the page

21. The settings page ends with a card holding a button "Sign out everywhere
    else". Pressing it opens a `ConfirmDialog` and calls nothing. Cancelling
    calls nothing.
22. Confirming calls `renew-session` and, only once that has succeeded,
    `sign-out-elsewhere`: each once, however often confirm is pressed. While
    either is out, the dialog's confirm button and the card's button read
    "Signing out…" and are disabled. Cancelling then closes the dialog and
    leaves the calls running.
23. When both succeed the dialog closes, the person stays on the settings
    page, signed in, and a notice says "Signed out everywhere else".
24. When either fails the dialog closes, the person stays signed in, the
    failure shows on the card as `ErrorDetails` in an element of role
    `alert`, with no toast, and the button works again, beginning with
    `renew-session`. The failure goes when the button is next pressed. A 401
    from either shows sign-in in place of the page instead.
    When the person has left the settings page while the calls were out, the
    calls run on: a success raises the notice wherever they are, and a
    failure raises an error toast, since the card is gone and they would
    otherwise think the other browsers signed out. The card holds the state,
    so on a return its button is ready again; a second run does no harm.
25. The card's, the dialog's and the notice's words exist in all five
    languages.
26. A page whose streams the server ended with their session shows sign-in
    with no reload when its cookie's session has ended, and carries on, with
    sign-in never shown, when the browser holds a newer session.

## Decisions

1. **One list of open streams in each process,** by user, by session and by
   network address, in a package of its own. It counts for the limits and
   ends streams. *Rejected:* the two `ratelimit.OpenLimit` counters beside a
   list, which are two records of one fact; `OpenLimit` has no other user
   and is deleted. *Rejected:* merging it with the wake-up lists of `notify`,
   which answer another question, who must hear that a game changed.
2. **The list is checked as a whole, once every five minutes, in one query.**
   **ADR, amends record 18.** *Rejected:* a look-up by each stream on a
   timer of its own, whose cost grows with every open tab. *Rejected:* a
   look-up at each heartbeat, which also never comes while a game is busy,
   since every message puts the heartbeat off. *Rejected:* every minute: the
   interval matters only for an announcement that was lost and for a session
   that runs out by itself.
3. **The end of a session is announced, in the transaction that deletes it.**
   Postgres delivers a notification when its transaction commits, so neither
   happens without the other. The announcement names the user, and each
   process checks that user's sessions on its list. *Rejected:* announcing
   after the commit, as game changes are, which can fail alone.
   *Rejected:* naming the session: its hash would go to every process for no
   gain.
4. **It travels on a Postgres channel of its own.** While a deploy replaces
   the backends, one from before this unit would log an error for a payload
   it does not know. It never hears a channel it does not listen on.
5. **A stream's session is checked once more when the stream joins the
   list.** The request was authenticated before that, so an end announced
   between the two would be missed until the next timed check. It costs one
   small query for a stream opened, shared by streams that open together.
6. **A stream whose session has ended is ended cleanly, not with
   `UNAUTHENTICATED`.** The page opens a cleanly ended stream again at once
   (`docs/live-state.md`), and the new request carries the cookie the browser
   holds now: refused, the page shows sign-in; accepted, it carries on.
   *Rejected:* ending it with `UNAUTHENTICATED`: a tab would show sign-in
   after another tab of the same browser had signed in again, though the
   browser is signed in.
7. **A failed check ends nothing.** "Could not be looked up" never means
   signed out, as for a request.
8. **One rule says when a session has ended,** in one Go function used for a
   request and for a check. The query returns the sessions' times and does
   not judge them.
9. **An open stream is not a use of its session.** A tab that makes no call
   and opens no stream for 14 days is signed out. The rule in
   `docs/sign-in.md` stands.
10. **The browser the button is pressed in stays signed in, by a new
    session.** *Rejected:* keeping its session: a copy of its cookie would
    stay signed in with it. *Rejected:* signing it out too: "Sign out" does
    that.
11. **It takes two calls: the browser gets its new session, and then every
    other one is ended.** The old session must not end before the browser
    holds the new one: its streams would be opened again with the old
    cookie, be refused, and the page would show sign-in. *Rejected:* one
    call, whose answer races the end of the streams. If the second call
    fails, the person has one session too many until they try again.
12. **The new session keeps the old one's last day,** so that renewing never
    makes a session outlast its 90 days.
13. **Only the person can do it,** from the settings page. *Rejected:* an
    admin's control: the allowlist governs only the creation of an account,
    so anyone signed out by an admin could sign in again at once. It belongs
    with a way to block an account, which does not exist.
14. **Both are plain HTTP endpoints beside sign-out,** not calls of the API,
    since a session's cookie is set where sessions are, in `internal/auth`.
    The page's compatibility number does not change.
15. **A request sent with the old cookie that reaches the server after both
    calls is refused, and its tab shows sign-in until it is reloaded.** It
    has to be under way for longer than both calls take. Accepted.

## Affected

### Binding

- **Endpoints:** `POST /api/auth/renew-session` and
  `POST /api/auth/sign-out-elsewhere`, as criteria 14 to 20 say.
  `POST /api/auth/sign-out` answers as it does today.
- **Intervals:** timed checks every 5 minutes; a failed check again after 10
  seconds; 3 seconds for a check's query.
- **Announcement:** the Postgres channel `session_ended`, with the user's id
  in decimal as the payload. The process that sends it hears it through
  Postgres as the others do. A payload that is no such id is logged as an
  error and ignored.
- **The listener:** still one connection for each process, listening on both
  channels. Announcements of games, users and the lobby do not change.
- **What must not change:** the schema and its migration; the messages, calls
  and fields in `proto/`, whose comments may change; what
  each stream sends and when; the heartbeat; the order in which a request is
  refused (`admit`); the limits on open streams and their refusal.
- **Text,** in `web/src/i18n/messages/en-GB.json` under
  `settings.signOutElsewhere`:

  | Key | English |
  |---|---|
  | `kicker` | Account |
  | `title` | Signed-in devices |
  | `description` | Left yourself signed in somewhere, or lost a device? Sign out of every other browser at once. You’ll stay signed in here. |
  | `button`, on the card and on the dialog's confirm button | Sign out everywhere else |
  | `working` | Signing out… |
  | `confirmTitle` | Sign out everywhere else? |
  | `confirmBody` | Every other browser you’re signed in on will be signed out. You’ll stay signed in here, and your games are kept. |
  | `cancel` | Cancel |

  The notice is `notice.signedOutElsewhere`, "Signed out everywhere else",
  and `signedOutElsewhere` is its `key` in the `Notice` type of
  `web/src/toast/toasts.ts`.

  The other four languages are translated from it, in the tone and form of
  address their settings already use, and shown when the work is presented.
- **Documents to change:** `docs/sign-in.md` (the endpoints; "Sessions": what
  ends a session's streams), `docs/live-updates.md` (the paragraph "The
  caller's session is looked up once", and "Announcements"), `docs/api.md`
  ("Open streams"), `docs/web-app.md` ("Signing in and out"),
  `docs/settings.md` (the card), `docs/architecture.md` (the
  package table: the new package, and `ratelimit` without its count of what
  is open), and `docs/adr/0018-the-page-owns-liveness.md`. Any other
  document the unit makes wrong is changed too.
- **A clean end has a second reason.** These say that a stream the server
  ends without an error means the server is stopping, and must also name the
  end of the stream's session: `docs/live-state.md` ("Keeping a stream
  open"), `docs/live-updates.md` ("The game stream", on how it ends), the
  comment on `WatchGame` in `proto/nommie/v1/game_service.proto`, followed by
  `scripts/generate`, and the comment in `web/src/live/liveStream.ts`.
- `docs/open-work.md` has a new entry, "The cost of the ten-second
  heartbeat", left uncommitted in the main checkout's working tree. It is
  part of this unit, stays, and goes up with the code.

### Suggested shape

- **`internal/openstreams`** (new):
  - `New(sessions Sessions, ends Ends, log) *List`. `Sessions` is
    `Ended(ctx, hashes, now) (ended hashes, err)`, which `auth.Service`
    provides; `Ends` is the notifier's watch, below. Both are interfaces
    declared here.
  - `Open(ctx, Stream{User, Session, Address}, perUser, perAddress)
    (context.Context, func(), error)`: counts, refuses with
    `ErrUserFull` or `ErrAddressFull`, or adds an entry. The context it
    returns is cancelled with the cause `ErrSessionEnded` when the entry's
    session has ended; the function removes the entry. The user's limit is
    looked at first, as today.
  - `Run(ctx)`: one loop that waits for a stream joining, an announcement,
    the five-minute ticker or the ten-second retry, gathers the hashes due
    and makes one query for them. It recovers from a panic and logs it, and
    goes on: a check that stopped for good would go unnoticed.
  - One mutex. No query runs while it is held.
- **`internal/notify`:** `SessionsEnded(ctx, tx, user)`, a function that runs
  `pg_notify` in the caller's transaction, and
  `(*Postgres).WatchSessions()`, which returns a wake-up channel, a function
  that takes the users announced since it was last called and whether every
  session must be looked at (after a reconnect), and a stop. The users are
  kept in a set until taken, so none is lost when several are announced at
  once. `listen` runs `LISTEN` for both channels and tells the two apart by
  `notification.Channel`.
- **`internal/storage`:** `DeleteSession` returns the user whose session it
  deleted, if any (`DELETE … RETURNING user_id`); `DeleteOtherSessions(user, keep hash)`;
  `SessionTimes(hashes)`, by `token_hash = ANY(…)`. Queries in
  `internal/storage/queries/sessions.sql`; run `scripts/generate`.
- **`internal/auth`:** `Middleware` also keeps the session's hash, for
  `SessionFrom(ctx)`; `Ended`, which takes a hash that has no row as ended;
  `Renew`, which stores a session with the old one's `expires_at`;
  `SignOutElsewhere`; `SignOut`, `SignIn` and `SignOutElsewhere` announce in
  their transactions. The housekeeping that deletes sessions already ended
  announces nothing.
- **`internal/api`:** `Config.Streams *openstreams.List`, whose `Run` must be
  running, as `Config.Lobby`'s must; `NewInterceptor` takes the list before
  the two limits and still panics on a limit below one. A handler built with
  no list is allowed as long as no stream is opened on it.
  `WrapStreamingHandler` runs the handler with the list's context and, when
  that context's cause is `ErrSessionEnded`, logs the line of criterion 10
  and returns nil whatever error the handler gave.
- **`cmd/server/main.go`:** makes the list and runs it with
  `background.Go`, beside the notifier.
- **`internal/ratelimit/open.go` and `open_test.go`:** deleted.
- **`web/src`:** `signOutElsewhere` in `api/auth.ts`, which makes the two calls
  and shares the request and the reading of failures with `signOut`, a 401
  being `UNAUTHENTICATED`; `signOutElsewhere` in `AppOptions`,
  `Services`, `main.tsx` and `test/renderApp.tsx`, beside `signOut`; a
  `SignOutElsewhereCard` last on `settings/SettingsPage.tsx`, using
  `ConfirmDialog`, `toasts.showNotice` and, on `UNAUTHENTICATED`,
  `session.signedOut()`. No code in
  `web/src/live` changes, only the comment named above.

## Open questions

None.

## Tasks

- [ ] Storage queries and functions; `scripts/generate`.
- [ ] `notify`: the second channel, `SessionsEnded` and `WatchSessions`.
- [ ] `auth`: `SessionFrom`, `Ended` and the shared rule, `Renew`,
      `SignOutElsewhere` and their endpoints; the announcements.
- [ ] `openstreams`.
- [ ] `api`: the interceptor and `Config`; delete `ratelimit.OpenLimit`.
- [ ] `cmd/server`: make and run the list.
- [ ] The lines of the existing Go tests that build a handler or an
      interceptor.
- [ ] The page: the call, the services, the card and the five languages.
- [ ] Tests of the criteria by the `test-engineer`, as `docs/testing.md`
      says; then plant faults and confirm they are caught.
- [ ] Amend record 18; change the documents listed.
- [ ] `scripts/test`, `scripts/lint`, a second `scripts/generate` that
      changes nothing, `scripts/vuln`.
- [ ] `code-reviewer`, given this plan's path and the branch.

## Notes
