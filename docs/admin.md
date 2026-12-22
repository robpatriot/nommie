# The admin pages

How an admin runs the site from the page: the users, with granting and
revoking the admin role, the audit log, and the last deploy's report. The code is in
`web/src/admin`; the server's side is `AdminService` (`docs/api.md`,
"Admin").

## The pages

- `/admin/users`, `/admin/audit` and `/admin/deploys`, under one row of tabs, a `nav` named
  "Admin sections" whose link to the page on screen is marked current.
  Each page's heading is its tab's name. `/admin` leads to the users.
- An admin reaches them by "Admin" in the brand's menu (`docs/web-app.md`,
  "Signed in"); the trail reads "Lobby / Admin".
- Both lists are paged lists (`docs/web-app.md`, "Paged lists"), twenty at
  a time: fetched on opening, retried after every failure with no error
  shown, stopped when the page is left, with "Show more" under them.
- The column is at most `--page-width` wide.

## Someone who is not an admin

At any of these addresses they see `AdminsOnly`: a joke from the game, "Admins
were led, and you haven't got one.", over the plain line "This page is for
admins only." and a link to the lobby. Its picture, an ace whose suit is a
key beside a hand of three cards, all dimmed as unplayable cards are, is
hidden from assistive technology. `AdminPage` renders the section
only for an admin, so nobody else's page asks the server for anything; the
server refuses every call of theirs in any case.

The role follows the user stream's `account` message with no reload: an
admin who loses it sees this page in place of the one open, its dialog
closed and its list's requests stopped; one who gains it sees the page.

## The users

- **Every account, newest first,** from the moment the page opens. A row
  (`UserRow`) is an `article` named by the display name, its heading, with
  the marker "Admin" for an admin and "you" on the viewer's own; the
  email; "ID 12"; and "Joined" with the date in a `time` element (medium
  date, in the page's language). A user sent with no joining date shows
  none.
- **The search** is a box named "Search by name or email", of at most 100
  characters. Its text is searched for 300 ms after the last change, by
  the app's clock. Control characters, which the server refuses, become
  spaces, and the ends are trimmed; a search the same as the one in force
  sends nothing. Until the delay passes the rows stay; while the search is
  out the loading line replaces them. Each search sent starts a new list,
  so an earlier one's late answer, and a "Show more" still out, change
  nothing. The search is never put in the address: it may be part of an
  email.
- **Granting and revoking.** Each row has "Grant admin" or "Revoke admin",
  disabled on the viewer's own row. Either opens a `ConfirmDialog` naming
  the person and their email, with the focus on "Cancel". Confirming sends
  the call once; while it is out the confirm button reads "Granting…" or
  "Revoking…" and every grant and revoke button is disabled.
  - On success the row takes the user the server answered with, and the
    search is not run again, so the admin keeps their place. No toast.
  - A failure raises an error toast and is not retried: the admin presses
    again, and a change already made succeeds. `UNAUTHENTICATED` raises
    none; the person sees sign-in.
  - The dialog is the page's, not the row's, since a search may remove the
    row while it is open. When it closes the focus goes to the row's
    button, or to the search box when the row is not on screen. Cancelled
    while the call is out, it closes and the focus goes to the search box;
    the call still runs to its answer, as it does when the page goes.

## The audit log

Fetched each time the page opens, so it is current. Each entry is a list
item, built by `auditView` (`auditModel.ts`):

- a sentence: "Ada made Kim an admin.", "Ada revoked Kim's admin role.",
  "Ada deleted the game “Friday game”.", "Ada became an admin on signing in,
  as there was no other." An entry of a kind the page does not know, or
  sent without a person or game name its sentence needs, reads "A change
  this page doesn't know was recorded.";
- when it was made, in a `time` element (medium date, short time);
- "Ada: ID 1" for each person sent, the actor first, since names change
  and need not be unique; for a deleted game, "Game 12" and the state it
  was in: not started, in progress, finished or abandoned.

## The deploys

The report the environment's last deploy wrote as it ended
(`docs/deployment.md`, "The deploy's report"), fetched each time the page
opens and asked for again after every failure, with no error shown.

- A headline says how it went, naming the version deployed, or the tag
  when it was deployed as `none` or `unknown`: "✅ The last deploy, of
  v2027.3.1, went through." or "❌ The last deploy, of v2027.3.1, failed
  with exit code 1."
- Under it, who started it, a person or the poller, and when it finished,
  in a `time` element (medium date, short time).
- Then a note that what follows is how the host stood when it finished,
  and `deploy/scripts/status`'s lines as a list of names and values in the
  monospace face, as the host printed them: they are not translated.
- With no report, "No deploy has left a report here yet."

The report is of the last deploy, not of now: a version tagged since, a
poller that has stopped, or `resume` and `values set` show only after the
next deploy.

## The gallery

`/dev/admin`, in development builds only, shows the users, the audit log
and the page for someone who is not an admin at 320, 480, 900 and 1280 px.
`?fixture=<id>&width=<px>` shows one alone; `&locale=` chooses the
language, and `&theme=` and `&scheme=` the look, as in the table's gallery
(`docs/game-room.md`). Its fixtures are built with `anAdminUser` and `anAuditEntry`
(`web/src/test/admin.ts`), which the tests use too. The rows, the tabs
(`AdminFrame`) and `AdminsOnly` take what they show as props and use no
services, so the gallery can show them.
