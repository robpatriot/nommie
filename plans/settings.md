# Settings and the display name

The first of two units that replace "the eighth pull request" of the back
end's track (`docs/setup/backend-stream.md`). The second, admin, has its own
design session and is not planned here.

## Goal

Let a signed-in person change their display name and their own settings
through the API, store both, and deliver them to every page the person has
open, over the user stream. The page's settings screen is not built here:
this unit is the back end and the API definitions only. The front end keeps
working unchanged, because its user stream ignores a message it does not
know (`web/src/live/liveUser.ts`).

## Acceptance criteria

"The caller" is the signed-in user making the call. Every criterion is
shown by an integration test through the API (`internal/api`), unless it
names another level.

### The settings and their defaults

1. A person who has never changed a setting has these, from `GetMe`:

   | Setting | Field | Default | Allowed |
   |---|---|---|---|
   | Colour scheme | `colour_scheme` | `COLOUR_SCHEME_SYSTEM` | system, light, dark |
   | Theme | `theme` | `THEME_STANDARD` | standard, high roller, oldtime |
   | Language | `locale` | `LOCALE_BROWSER` | browser, en-GB, fr-FR, de-DE, es-ES, it-IT |
   | Confirm before a card is played | `confirm_card_play` | true | true, false |
   | Pause length | `pause_ms` | 2000 | 0 to 10000, whole milliseconds |
   | Pause between tricks | `pause_between_tricks` | true | true, false |
   | Pause at the end of a round | `pause_at_round_end` | true | true, false |

2. `GetMeResponse` carries the caller's settings in a new field `settings`,
   beside `user`.

### Changing a setting

3. `UserService.SetSetting` names exactly one setting and its new value.
   It answers with all seven of the caller's settings as they then stand.
   A later `GetMe` returns the same.
4. Changing one setting leaves the other six as they were. Shown for each
   of the seven.
5. A change by one person alters nothing of another person's settings.
6. Setting a value to what it already is succeeds and answers the settings
   unchanged.
7. `pause_ms` of 0 and of 10000 are accepted. `pause_ms` of -1 and of 10001
   are refused with `VALIDATION_ERROR`, parameter `field` = `pause_ms`, and
   nothing is stored.
8. A request that names no setting is refused with `VALIDATION_ERROR`,
   `field` = `setting`.
9. A request whose setting is an enum left at its zero value
   (`THEME_UNSPECIFIED`, say), or a number the enum does not define, is
   refused with `VALIDATION_ERROR` and `field` the setting's name
   (`colour_scheme`, `theme` or `locale`). Nothing is stored.
10. `SetSetting` without a session is refused with `UNAUTHENTICATED`, as
    every call is.

### Changing the display name

11. `UserService.SetDisplayName` stores the name with the spaces at its
    ends removed and each run of whitespace inside it collapsed to one
    space, and answers with the caller's `User` holding the stored name.
    `"  Sam   Smith "` is stored as `"Sam Smith"`. A later `GetMe` returns
    it.
12. A name of 20 characters is accepted; 21 is refused with
    `VALIDATION_ERROR`, `field` = `display_name`. Characters are counted,
    not bytes: a name of 20 characters that are each several bytes long is
    accepted. The count is taken after the whitespace is tidied.
13. An empty name, or one of whitespace alone, is refused with
    `VALIDATION_ERROR`, `field` = `display_name`.
14. Two people may hold the same display name.
15. Signing in again does not put the provider's name back: after a change
    of name and a new sign-in as the same person, `GetMe` returns the
    changed name. (Integration test in `internal/auth` or `internal/api`,
    with the fake identity provider.)
16. A change of display name moves no game's version. After it, `GetGame`
    on a game the person is seated in returns the same version as before,
    with the new name on their seat.
17. A game named by default after its host (`"Sam's game"`) keeps that name
    when the host changes their display name.

### The user stream

18. `WatchUserResponse` has a third kind of message, `account`: the
    caller's `User` (id, display name, admin) and their settings.
19. `account` is the first message of every `WatchUser` stream, whatever
    `last_token` is sent. The message after it is what was the first
    before this unit: the list of waiting games, or a heartbeat when
    `last_token` names the list as it stands.
20. When the caller changes a setting through any server process, each of
    their open `WatchUser` streams sends an `account` message holding the
    new settings. Shown with a stream open before the change.
21. The same holds for a change of display name: each open stream sends an
    `account` message with the new name.
22. A change by one person sends nothing on another person's stream.
23. A change whose announcement is lost still arrives: after 10 seconds in
    which the stream sent nothing, it reads the account and sends it if it
    differs from the last one it sent. If neither the list nor the account
    changed, it sends a heartbeat, as now. (Unit test in
    `internal/userstream`, with the recording sink and `testing/synctest`,
    as the existing tests of the silence.)
24. A wake-up that finds the account unchanged sends no `account` message.
    (Unit test in `internal/userstream`.)
25. The heartbeat's token still names the list of waiting games alone: a
    change of settings or of name does not change it.
26. A read of the account that fails ends the stream with the error a call
    would answer, as a failed read of the list does. (Unit test in
    `internal/userstream`.)

### The lobby

27. When someone seated in a game not yet started changes their display
    name, an open `WatchLobby` stream that lists the game sends its lists
    again with the new name, without any change to the game.

### Announcements

28. An announcement that a user changed, made through one `notify.Postgres`,
    wakes a `WatchUser` watcher of that user held by another
    `notify.Postgres` on the same database, and wakes no watcher of another
    user and no watcher of any game. With the lobby's mark it wakes lobby
    watchers too; without it, none. (Integration test in `internal/notify`.)

### The request check

29. An enum in a request that is a member of a oneof, and is not the
    member set, is not refused. An enum that is the member set is checked
    as any other enum is. Enums outside a oneof are checked as before: a
    `PlayCard` with no card is still refused for `card.rank`. (Unit test of
    the check; the existing tests of it still pass unchanged.)

### Storage

30. Every user created through `storage.CreateUser` has a settings row; the
    racing first sign-ins of one account (the conflict path of
    `InsertUser`) leave exactly one. (Integration test in
    `internal/storage`.)
31. The database refuses a `pause_ms` of -1 and of 10001 written straight
    to `user_settings`. (Integration test in a new file,
    `internal/storage/settings_constraints_test.go`. The limit on a display
    name's length is already in the schema and already tested.)

### Checks

32. `scripts/lint` passes, including buf's comparison with `main`: the
    changes to the definitions break no page loaded before them.
33. `scripts/test frontend` passes with the regenerated TypeScript and no
    other change under `web/`.

## Decisions

1. **The unit is settings and the display name alone.** Admin (user search,
   granting and revoking, the audit log, an admin's deletion of a game) is
   a second unit with its own design session. Reason: the two share no code
   beyond the `users` table, and each plan stays small enough to implement
   and review from the plan alone. Rejected: one unit, as the track file
   listed it.

2. **A change of display name moves no game's version and is not sent on
   the game stream.** A page showing a game shows the new name with the
   next snapshot it receives, since every snapshot reads the names afresh.
   The lobby's lists refresh at once, because the change is announced with
   the lobby's mark and those lists are compared by content. Reason: a
   change of name is rare and cosmetic. Rejected: moving the version of
   each open game the person sits in, which would refuse other players'
   actions already on their way for a change that altered nothing they
   decided on; and sending a snapshot at an unchanged version, which breaks
   the rule that no snapshot repeats a version, on which the page confirms
   its pending moves.

3. **The pause length is whole milliseconds, 0 to 10000.** Reason: an
   integer has no rounding differences between Go, Postgres and the
   browser, and the limit stops a mistyped value holding the table for
   minutes. Milliseconds are the stored and sent form only: a person
   never sees or types them. The settings page shows and takes seconds,
   with one decimal place at most ("2", "1.5"), and converts. Rejected: a decimal
   number of seconds with no limit (v2), whole seconds only, and a limit of
   60 seconds.

4. **Three themes: standard, high roller and oldtime,** all to be offered
   openly on the settings page. v2 defined oldtime and hid it. The server
   only stores the choice; the palettes are the front end's.

5. **Settings and the account travel on the user stream, in one `account`
   message, always sent first. (ADR)** `WatchUser` is open on every page,
   so a change reaches every tab with no new stream. The message holds the
   whole `User` and the whole `Settings`, so a later change to anything on
   it (an admin flag granted, in the next unit) needs only an
   announcement. It is sent at every opening, with no token of its own: it
   is a few bytes, and a token would add a second thing for the page to
   send back. The stream remembers the last account it sent and sends
   another only when what it reads differs. Rejected: a stream of its own
   (a third connection in every tab); a token for the account in
   `WatchUserRequest`; settings polled by the page.

6. **`GetMe` also returns the settings.** It is the page's first call, so
   the page can draw in the right language and theme before any stream
   opens. Rejected: the stream as the only source, which would draw the
   page once with defaults and again when the first message arrives.

7. **One call, `SetSetting`, whose request is a oneof naming one setting.
   (ADR)** Each change sets one value outright and the last write wins, so
   two tabs that change different settings never undo each other.
   It carries no version. It answers with all the settings, for the page
   that made the change; other tabs learn from the stream. Rejected: a call
   that replaces all settings at once (a tab holding old values would
   overwrite another tab's change); one call for each setting (seven calls
   that differ in a type); `optional` fields in one message, which allow
   several at once and need the same change to the request check anyway.

8. **The request check lets an enum be absent when it is a member of a
   oneof that is not the member set.** Without this every `SetSetting`
   would be refused: the check looks at every enum a request could hold,
   and the two unset enum settings read as unspecified. Which member, if
   any, is set is checked by the handler. The rule for every other enum is
   unchanged. Rejected: wrapping each enum setting in a message of its own,
   which the check also searches when absent.

9. **"Use the browser's language" and "use the system's colour scheme" are
   named values** (`LOCALE_BROWSER`, `COLOUR_SCHEME_SYSTEM`), not unset
   fields. Reason: every enum of the API keeps zero for "unspecified", and
   an unset value must never be taken for a choice.

10. **Settings are a table, `user_settings`, one row for each user, made
    with the user.** `storage.CreateUser` inserts it in the caller's
    transaction. The defaults are the columns' defaults and are written
    nowhere else. A user with no row is a fault, answered `INTERNAL`.
    Rejected: a row made on the first change, which puts the defaults in
    two places (the columns and the code that answers for a missing row);
    columns on `users`, which the session look-up reads on every call.
    The fixed sets are Postgres enum types, as `game_phase` is.

11. **A new package, `internal/account`, holds a person's own account:**
    reading it, changing the display name and changing a setting. Reason:
    `internal/auth` is sign-in and sessions, and `internal/gameservice` is
    games. The rule for a display name (its tidying and its limit) is
    written once, and sign-in uses the same one.

12. **A second kind of announcement: "this user changed".** It names the
    user and may carry the lobby's mark, and names no game. It goes on the
    same Postgres channel in the same JSON shape, with the game left out.
    A heard announcement is malformed only if it names no game, no user
    and no lobby mark. Rejected: a second channel, which needs a second
    `LISTEN` and a second place to handle a lost connection.

13. **No new error code.** Every refusal here is a malformed request:
    `VALIDATION_ERROR` with the field.

14. **The signed-in person's email is not added to `User`.** v2's menu
    showed it; whether the new page does is the front end's to raise.

## Affected

Two kinds of statement follow, and they bind differently.

- **Binding:** the acceptance criteria, the decisions, and everything
  under "Binding" below. Departing from any of it is a decision the plan
  does not settle: stop and ask.
- **Suggested:** everything under "Suggested shape" below. It was written
  from reading the code, and none of it has been compiled or run. Follow
  it where it works. Depart from it where it does not work, or where
  something simpler meets the same acceptance criteria and decisions,
  without stopping to ask; record each departure and its reason in
  "Notes". A departure may change no acceptance criterion, no decision
  and nothing under "Binding".

### Binding

#### Definitions: `proto/nommie/v1/user.proto`

Add, then run `scripts/generate`. Every message and field carries a
comment, as the file's existing ones do.

```proto
service UserService {
  // existing GetMe, WatchUser
  rpc SetDisplayName(SetDisplayNameRequest) returns (SetDisplayNameResponse);
  rpc SetSetting(SetSettingRequest) returns (SetSettingResponse);
}

message GetMeResponse {
  User user = 1;
  Settings settings = 2;
}

enum ColourScheme {
  COLOUR_SCHEME_UNSPECIFIED = 0;
  COLOUR_SCHEME_SYSTEM = 1;
  COLOUR_SCHEME_LIGHT = 2;
  COLOUR_SCHEME_DARK = 3;
}

enum Theme {
  THEME_UNSPECIFIED = 0;
  THEME_STANDARD = 1;
  THEME_HIGH_ROLLER = 2;
  THEME_OLDTIME = 3;
}

enum Locale {
  LOCALE_UNSPECIFIED = 0;
  LOCALE_BROWSER = 1;
  LOCALE_EN_GB = 2;
  LOCALE_FR_FR = 3;
  LOCALE_DE_DE = 4;
  LOCALE_ES_ES = 5;
  LOCALE_IT_IT = 6;
}

message Settings {
  ColourScheme colour_scheme = 1;
  Theme theme = 2;
  Locale locale = 3;
  bool confirm_card_play = 4;
  int32 pause_ms = 5;
  bool pause_between_tricks = 6;
  bool pause_at_round_end = 7;
}

message SetDisplayNameRequest {
  string display_name = 1;
}

message SetDisplayNameResponse {
  User user = 1;
}

message SetSettingRequest {
  oneof setting {
    ColourScheme colour_scheme = 1;
    Theme theme = 2;
    Locale locale = 3;
    bool confirm_card_play = 4;
    int32 pause_ms = 5;
    bool pause_between_tricks = 6;
    bool pause_at_round_end = 7;
  }
}

message SetSettingResponse {
  Settings settings = 1;
}

message Account {
  User user = 1;
  Settings settings = 2;
}

// in WatchUserResponse's oneof:
Account account = 3;
```

Update the comments of `UserService`, `WatchUser` and `WatchUserResponse`,
which say the stream sends the waiting games and nothing else.

#### Schema: `internal/storage/migrations/0001_initial.sql`

Edited in place, after `users`:

```sql
CREATE TYPE colour_scheme AS ENUM ('system', 'light', 'dark');
CREATE TYPE theme AS ENUM ('standard', 'high_roller', 'oldtime');
CREATE TYPE locale AS ENUM ('browser', 'en-GB', 'fr-FR', 'de-DE', 'es-ES', 'it-IT');

CREATE TABLE user_settings (
    user_id              bigint        PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    colour_scheme        colour_scheme NOT NULL DEFAULT 'system',
    theme                theme         NOT NULL DEFAULT 'standard',
    locale               locale        NOT NULL DEFAULT 'browser',
    confirm_card_play    boolean       NOT NULL DEFAULT true,
    pause_ms             integer       NOT NULL DEFAULT 2000 CHECK (pause_ms BETWEEN 0 AND 10000),
    pause_between_tricks boolean       NOT NULL DEFAULT true,
    pause_at_round_end   boolean       NOT NULL DEFAULT true
);
```

with a comment saying the row is made with its user and the defaults live
here alone. The matching drops go in the file's down section, if it has
one. Run `just db-reset` afterwards for the development database.

#### Existing tests that stop compiling

- Existing test files that stop compiling are the implementation
  session's to mend, changing no assertion: every test file that builds
  `api.Config`; `internal/api/helpers_test.go`, whose `userFunc` implements the user
  service's handler and needs the two new calls; and the fakes of
  `api.Notifier`, which need `UserChanged` (`aiRecorder` in
  `internal/api/aiturns_integration_test.go`, `announced` in
  `announce_integration_test.go`, `recorded` in
  `userannounce_integration_test.go`).

#### The fakes of `internal/userstream`

The fakes in `internal/userstream/userstream_test.go` are the
implementation session's to bring up to date, so that the existing tests
compile, changing no assertion.

#### Documents

- `docs/api.md`: the two calls and what they refuse under "The calls" and
  "What a request must hold"; `GetMe`'s settings; the exception to "No enum
  may be left unspecified".
- `docs/live-updates.md`: the user stream's `account` message, when it is
  sent, and the announcement that a user changed, in "Announcements" and
  "The user stream". The sentence "A change of display name is one" under
  the game stream stays true; add that the name shows with the next
  snapshot.
- `docs/architecture.md`: `account` in the map of the code.
- `docs/sign-in.md`: a display name set at sign-up is never overwritten by
  a later sign-in, if it does not say so.
- `docs/adr/`: a record for decisions 5 and 7, as `docs/adr/README.md`
  says. They are the first records, so they take numbers 1 and 2 unless
  `origin/main` has gained one.
- `docs/rewrite/decisions.md`:
  - D-08 says `WatchUser` carries the waiting games "and nothing else":
    it now also carries the account, with the settings.
  - D-35 says "pause length in seconds, defaulting to 2": it is stored and
    sent as whole milliseconds, 0 to 10000, defaulting to 2000; the page
    may show seconds.
  - D-01's line "Settings: theme, colour scheme, ..." gains the themes:
    standard, high roller and oldtime, all offered.
  - D-17's table and D-27 need no change.
- `docs/setup/backend-stream.md`: this unit built; the admin unit next,
  with these points added for its design session: granting or revoking
  admin can tell the person's open pages by calling `notify.UserChanged`,
  since the `account` message already carries the flag; the existing
  point on `storage.LockAdmins` stays. `docs/setup/handover-to-claude-code.md`:
  the back end's status line and the order of work, where "settings and
  admin" becomes this unit done and admin next.
- `docs/setup/frontend-stream.md`: under step 8, what the page now has to
  use: `GetMe`'s settings, the `account` message, `SetSetting`,
  `SetDisplayName`, the three themes with oldtime offered, and the pause
  length in milliseconds. The settings page must show and take the pause
  in seconds, with one decimal place at most, and convert: nobody is asked
  for milliseconds. Also a point for that step's design to raise: the
  page is static, so its first paint comes before `GetMe` answers. v2
  avoided a flash of the wrong theme by keeping the theme and colour scheme
  in `localStorage`, read by a small script before the first paint, and the
  locale in a cookie. v2 also kept tabs of one browser in step through
  the `storage` event, applying what it heard without writing it back.
  Here the `account` message does that for every tab and device, and it
  reaches the tab that made the change too: decide how that tab treats its
  own change coming back, so that a control changed twice quickly does not
  flick to the first value. And decide what a signed-out page shows, which
  has no stream: v2 put the defaults back on signing out.

#### What must not change

- `internal/engine`, `internal/gameservice`, `internal/gamestream` and
  `internal/lobbystream`: no code changes. The lobby refreshes through the
  existing lobby mark.
- Nothing under `web/` but the regenerated `web/src/gen`.
- The heartbeat of `WatchUser`, its token and `WatchUserRequest`.
- No error code is added, and `internal/apierror` does not change.
- The v2 checklist's lines on settings (section J of
  `docs/rewrite/v2-reference/v2-test-scenarios.md`, "Current user") are
  covered by the existing tests of `GetMe`; its lines on admin belong to
  the next unit.

### Suggested shape

#### Storage: `internal/storage`

- `queries/users.sql`: `InsertUserSettings` (`INSERT INTO user_settings
  (user_id) VALUES ($1) ON CONFLICT DO NOTHING`); `AccountByID`, one row
  joining `users` and `user_settings` (id, display name, admin and the
  seven settings; no email); `SetDisplayName`; and one `UPDATE` for each
  setting. Every write is one statement that changes one column and
  returns the whole account, the same columns as `AccountByID`, by joining
  the other table: `UPDATE user_settings s SET theme = $2 FROM users u
  WHERE s.user_id = $1 AND u.id = s.user_id RETURNING ...`, and for the
  name `UPDATE users u SET display_name = $2 FROM user_settings s WHERE
  u.id = $1 AND s.user_id = u.id RETURNING ...`. No second statement reads
  the account back.
- `accounts.go`: a `Settings` struct with Go types of its own for the three
  fixed sets (the generated `db` types do not leave the package);
  `Account` (`ID`, `DisplayName`, `Admin`, `Settings`); and
  - `AccountByID(ctx, conn Conn, id engine.PlayerID) (Account, error)`;
  - `SetDisplayName(ctx, conn Conn, id engine.PlayerID, name string) (Account, error)`;
  - one setter for each setting, of the same shape, such as
    `SetTheme(ctx, conn Conn, id engine.PlayerID, theme Theme) (Account, error)`.

  Each returns `ErrNoUser` when no row comes back, whether the user or the
  settings row is the one missing. The caller always has a session, so
  either is a fault: nothing gives `ErrNoUser` a code, and it is answered
  `INTERNAL`. `CreateUser` also runs `InsertUserSettings`.

#### New package: `internal/account`

- `Service`, built by `New(pool, log)` in `cmd/server/main.go`.
- `Get(ctx, id) (storage.Account, error)`.
- `SetDisplayName(ctx, id, name) (storage.Account, error)`: tidies the
  name, refuses an empty or over-long one with `InvalidNameError`, stores
  it, returns the account.
- `Set(ctx, id, change Change) (storage.Account, error)`: `Change` is a
  sealed interface with one type for each setting, each holding its value
  (the linter then makes every switch over it complete). Refuses a pause
  outside the range with `InvalidPauseError`.
- `MaxDisplayName`, `MaxPause` and the exported function that tidies a
  name's whitespace. `internal/auth` uses the first and the last, and its
  own `MaxDisplayName` is removed; callers of it change to the new one.
- It imports no generated API code and does not create API errors.

#### Announcements: `internal/notify`

- `Postgres.UserChanged(ctx, id engine.PlayerID, lobby bool) error`.
- `announcement.Game` gets `omitempty`. The listener's check for a
  malformed announcement changes as decision 12 says. `wake` already does
  the right thing with a game of 0.
- The package comment and `WatchUser`'s comment change: a user's watcher is
  now woken for a change to the account too.

#### The user stream: `internal/userstream`

- A second small interface, `Accounts`, with
  `Get(ctx, player) (storage.Account, error)`, which `account.Service`
  satisfies. Its tests use a fake, as they do for `Games`.
- `Sink` gains `Account(storage.Account) error`.
- `New` takes the accounts reader as well.
- `Run`: after watching and before the list, read the account through
  `liveness.Read` and send it, always. Then the existing opening: the list
  if it differs from the one the token names, else a heartbeat. The
  heartbeat at opening is decided by whether the list was sent, not by
  whether anything was.
- On every wake-up and at the silence: update the list as now, and read
  the account and send it if it differs from the last sent (compare the
  values). A heartbeat follows at the silence only if neither was sent.
- The package comment changes: the stream is of a person's account and
  waiting games.

#### The API: `internal/api`

- `api.go`: `Config` gains `Accounts *account.Service`. `Notifier` gains
  `UserChanged`. `userService` is built with the accounts service, the
  notifier and the log. Every `api.Config{` gains the field: find them
  with `grep -rn "api.Config{" cmd internal`.
- `user.go`:
  - `GetMe` reads the account through the service and returns `user` and
    `settings`. The user's id still comes from the session.
  - `SetDisplayName` and `SetSetting`. `SetSetting` refuses a request with
    no member set (`VALIDATION_ERROR`, `setting`), turns the member into an
    `account.Change`, and names the service's errors:
    `InvalidNameError` → `display_name`, `InvalidPauseError` → `pause_ms`,
    through the existing `invalid` helper.
  - After a successful change each announces it with `UserChanged`, in the
    way `gameService.announce` does: with a context that outlives the
    caller, within `callTimeout`, and logging a failure as a warning that
    fails nothing. `SetDisplayName` sets the lobby's mark; `SetSetting`
    does not. A `SetSetting` that changed nothing may announce anyway: a
    wake-up is not a change.
  - `userSink.Account` sends the `account` message.
- `convert.go`: the three enums to and from the wire, each switch complete.
- `validate.go`: decision 8. A field for which
  `field.ContainingOneof() != nil`, whose kind is an enum, and which
  `message.Has(field)` reports unset, is skipped. Nothing else changes.

#### `cmd/server/main.go`

Build `account.New` and pass it in `api.Config`.

## Open questions

None.

## Tasks

- [ ] Definitions in `user.proto`; `scripts/generate`.
- [ ] Schema, queries and `scripts/generate`; `storage` types and
      functions; `CreateUser` makes the settings row.
- [ ] `internal/account`, and `internal/auth` moved onto its limit and its
      tidying function.
- [ ] `notify.UserChanged` and the changed check of a heard announcement.
- [ ] `internal/userstream`: the account, at opening and on change; its
      fakes in `userstream_test.go` updated so the existing tests compile
      (the implementation session's, as helpers are).
- [ ] `internal/api`: the check of a request, the conversions, `GetMe`, the
      two calls, the sink, `Config`; the test helpers that build
      `api.Config`.
- [ ] `cmd/server/main.go`.
- [ ] Tests from the acceptance criteria, by the `test-engineer`; then
      planted faults, as `docs/testing.md` says. Existing tests that assert
      the first message of `WatchUser` are named to it to change
      (`internal/api/userstream_integration_test.go`,
      `internal/api/userannounce_integration_test.go`,
      `internal/userstream/userstream_test.go`).
- [ ] Documents, the two records in `docs/adr/`, and the setup documents.
- [ ] `code-reviewer`; then `scripts/generate` twice (the second changes
      nothing), `scripts/test backend --integration`, `scripts/test
      frontend`, `scripts/lint` and `scripts/vuln`.

## Notes
