# Handover: where the work stands

Last updated 2026-12-15. This folder is temporary: delete it once the setup
stages below are finished.

## Read first

A new session reads this document, then:

1. `docs/architecture.md`: how the parts fit together, the map of the code,
   and where a change belongs.
2. The file of the track in hand (below). It names the decisions and the
   topic documents to read for that track.
3. `docs/rewrite/decisions.md`: the authority on what to build. Read the
   build order (D-51) and the decisions the track's file names, not the
   whole document.
4. `docs/rewrite/open-items.md`: the items not yet decided. On reaching a
   step, look there for its items.
5. `docs/game-rules.md` and `docs/testing.md`.

`docs/rewrite/v2-reference/` describes how the Rust version behaves. It is
background, not instruction: read a file when work reaches its area.

## Tracks

| Track | File | Where it stands |
|---|---|---|
| Back end: the API and sign-in (step 6) | `backend-stream.md` | Nine pull requests merged, the last being local staging (`docs/staging.md`). `TestSignOutOverHTTP` failed once on 2026-12-15 because its sign-in failed; why is not known. A test sign-in that fails now stops its test and shows the service's log: if it happens again, start from that log. Next: public staging, a unit with its own design session |
| Front end (step 7) | `frontend-stream.md` | Seven steps of eight done. The eighth is done in six parts: the lobby and the header, settings, the history, admin, the themes, the guide. The lobby and the header are done. Next: settings |
| AI players (step 8) | `ai-players-stream.md` | The valuation of trumps was corrected (trumping counted round by round, a trump's own discount for waiting), worth about seven points; the bid probe is deleted. Reckoner, the strong player, is selectable and the default. `simulator worth`, a calibration report of the valuation, is built, and the two faults it showed are corrected, worth about three points. Each personality has a version that players see, on the setup page and in the scores panel, and a game does not start while a seat holds an AI player no longer offered. Each player is a package of its own: the framework in `internal/ai`, the shared facts in `internal/ai/toolkit`, each player beside them. A personality is added in one place, the table in `internal/ai/player.go`: the API carries labels and sends the offered list, and the page, the simulator and the lint rules follow the table. Three v2 players are ported as personalities, all offered at strong only: Strategic as Strategist at version 1.3, Tactician at 1.4 and Heuristic at 1.1, the last two under their own names. A throwaway prototype measured sampling card play: it gains 8 to 15 points in every line-up, so it goes into Reckoner's card play as Reckoner 2.0, not as a new personality; bidding and trump gained little and are not pursued yet. Next: designing sampling in Reckoner's card play, with a budget of playings-through that keeps the longest decision within 50 ms |
| Simulator (step 8) | `simulator-stream.md` | First version complete. Further work only when a player is blocked for want of it |
| Deployment (steps 9 to 11) | `deployment-stream.md` | Local staging is built on Swarm, with the deploy script production will use. One check is left for production (callers' addresses). Everything stays on the development machine until settled; production is a later, separate step. Next: public staging, on the back end track |
| Test speed | `test-speed.md` | A full integration run takes about 19 seconds on the development machine, paced by the API's whole-game test. Three units on CI's e2e job are done: the deploy script waiting for convergence itself (a deploy with nothing changed takes 6 to 7 s locally, from about 22), faster image builds with a lighter Playwright install (all three images from empty caches in 21 to 24 s locally, from 53 to 60), and the browser tests on two workers (the browser part 1.3 to 1.7 min locally, from 2.4 to 2.5). Next: a look at the first ten full CI runs since the two workers (`test-speed.md`, "Open"); then, on the integration tier, a test AI player for one game service test, for determinism. Other levers are each a decision to raise first |

Steps 1 to 5 of the build order (the skeleton, the streaming spike, the
engine, the AI player interface, storage) are finished.

Also in this folder: `environment.md` (the development machine, cloud
sessions and CI) and `parallel-streams.md` (what is open and not yet
proven about parallel streams).

## The order of work from here

A recommended order, not a required one: a task may be taken out of turn
unless it depends on one not yet done. Each switch between back end and
front end comes only where a step needs the other.

1. Step 7, eighth step (`frontend-stream.md`), in the five parts left:
   settings, the history, admin, the themes, the guide.
   It comes before public staging so that whoever is first shown the site
   meets a whole app.
2. Public staging (`backend-stream.md`): local staging's stack under a real
   name on port 443, with Google sign-in.

The AI players (step 8) depend on none of these and go on beside them:
the sampling player.

## Standing points

- **`main` is protected** by a ruleset on GitHub;
  `docs/development.md` records its settings.
- **Every decision made is recorded:** D-01 to D-51, with what is still
  undecided in `open-items.md`. `decisions.md` is edited in place until
  the rewrite has superseded v2; its opening says how its content is
  sorted before it is deleted. That sorting has begun, area by
  area ("Later setup stages"): a decision already sorted is gone from the
  file, so its numbers have gaps.
- **Nothing permanent cites a decision.** Code, configuration and the
  permanent documents name no decision or open item;
  `.claude/rules/rewrite.md` holds the rule.

## Later setup stages

Stage 1 of the setup is built: `CLAUDE.md`, the rules in `.claude/rules/`
(`claude-setup.md` holds its principles), the two subagents and their
hooks, the format hook and `scripts/test`.

Stage 2 is built and in use: a design session on Fable that ends with a
plan, an implementation session on Opus that works from it, the
`plan-reader` subagent, the review against the plan with its cap of two
rounds, and the records in `docs/adr/` (`CLAUDE.md`, "Design, then
implementation").

`scripts/worktree` has no automated tests. Its handling of a dropped
unit's plan (`--drop-plan`) was checked by hand, in a scratch clone with a
bare repository as its origin and a stand-in for `gh` on the path.

`scripts/pr` has no automated tests either. It was checked by hand in the
same way: its refusals, a plan with uncommitted edits, `main` moved with and
without a conflict, a merge concluded after its conflicts were resolved, and
a branch whose pull request had already merged.

Each later stage is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| Move the lasting decisions of finished areas from `docs/rewrite/decisions.md` to `docs/adr/` | In hand, one area to a pull request, each a documents-only unit. Done: the engine and storage, the API, connections and sign-in, the architecture less D-06, the process, testing, and the lifecycle and the lobby, as records 5 to 35 and `docs/table-rules.md`. D-06 is untouched: Caddy is not yet in the repository, and a record describes what was built, so it moves with the deployment decisions. Next, each when its area is finished: the AI players (D-30 to D-32), the front end (D-33 to D-37), deployment (D-06, D-47 to D-51), and the scope and goals (D-01, D-02 and the opening). Ask which is finished before starting one. The pattern: sort every paragraph of a decision as the opening of `decisions.md` says, then delete the decision, heading and all, and leave no note of where it went. Keep under its heading only what is not yet built. Remove every citation of a deleted decision, in `docs/rewrite/` and `docs/setup/`. A record is for a choice that is costly to reverse, has a reason or a rejected alternative that was written down, and is not already plain from the code: one for each such choice, about forty lines, holding the choice and not a description of how it works. Write nothing to a topic document that the code, its comments or its configuration already say. Show the sorting in the summary for review |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears |
