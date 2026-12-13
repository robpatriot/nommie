# Handover: where the work stands

Last updated 2026-12-13. This folder is temporary: delete it once the setup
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
| Back end: the API and sign-in (step 6) | `backend-stream.md` | Eight pull requests merged, the eighth in two units: settings and the display name, then admin. The ninth's first unit, `just dev`, is built. Next: its second, the staging stack |
| Front end (step 7) | `frontend-stream.md` | Six steps of eight done, the last being pauses and the displayed moment. Next: setup and Game Over, after the back end's eighth and ninth pull requests |
| AI players (step 8) | `ai-players-stream.md` | The five switches settled: four pieces of reasoning removed, no number changed. Next, a design session chooses between the sampling player and finding why higher bids fail |
| Simulator (step 8) | `simulator-stream.md` | All 5 steps done, the last being bids set against tricks. First version complete; further work only when a player is blocked for want of it |
| Deployment (steps 9 to 11) | `deployment-stream.md` | Nothing built. The approach was agreed on 2026-12-12: Docker Swarm from step 9, releases by tag, backups. Next: the Swarm spike, which the back end's staging stack waits for |
| Test speed | `test-speed.md` | Batches run at once; fewer whole games; storage tests trimmed; no compressed answers in the game tests; a game loaded in one round trip; the tests of the API parallel, but one. Next: a test AI player for one game service test, for determinism. The run is paced by the API's whole-game test; other levers open, each a decision to raise first |

Steps 1 to 5 of the build order (the skeleton, the streaming spike, the
engine, the AI player interface, storage) are finished.

Also in this folder: `environment.md` (the development machine, cloud
sessions and CI) and `parallel-streams.md` (what is open and not yet
proven about parallel streams).

## The order of work from here

Agreed on 2026-12-09 as a recommended order, not a required one. A task
may be taken out of turn unless it depends on one not yet done; the list
names those dependencies.

The order, chosen so that each switch between back end and front end
comes only where a step needs the other:

1. Step 6, eighth pull request: settings and the display name, then
   admin (both done).
2. Step 6, ninth pull request: `just dev` (done), and the staging stack
   with Caddy. The staging stack waits for the deployment track's Swarm
   spike (`deployment-stream.md`): it was to be built on Compose, and
   staging now runs on Swarm if the spike succeeds (agreed on 2026-12-12).
3. Step 7, seventh step: setup, Game Over and the complete game in a
   browser, whose two-instance part runs on the staging stack.
4. Step 7, eighth step: the lobby lists, the history, settings, admin and
   the guide, which need finished games and the eighth pull request.

## Standing points

- **`main` is protected** by a ruleset on GitHub; D-46 records its
  settings.
- **The rewrite decisions are complete:** D-01 to D-51, with the rest in
  `open-items.md`. `decisions.md` is edited in place until the rewrite has
  superseded v2; its opening says how its content is sorted before it is
  deleted.
- **Nothing permanent cites a decision.** Code, configuration and the
  permanent documents name no decision or open item;
  `.claude/rules/rewrite.md` holds the rule. The rules of the table (the
  pregame, leaving, returning, the host) have no permanent document yet:
  the engine's specification tests say only "the rules of the table". Give
  them one when the decisions are sorted.

## Later setup stages

Stage 1 of the setup is built: `CLAUDE.md`, the rules in `.claude/rules/`
(`claude-setup.md` holds its principles), the two subagents and their
hooks, the format hook and `scripts/test`.

Stage 2 is built and not yet used on a unit of work: a design session on
Fable that ends with a plan, an implementation session on Opus that works
from it, the `plan-reader` subagent, the review against the plan with its
cap of two rounds, and the records in `docs/adr/` (`CLAUDE.md`, "Design,
then implementation"). After its first few units, look at: whether plans
were enough to implement from, whether the test engineer's tests cover the
acceptance criteria on Sonnet or it should move to Opus, and whether the
limits that define "stuck" are right.

`scripts/worktree` has no automated tests. Its handling of a dropped
unit's plan (`--drop-plan`) was checked by hand, in a scratch clone with a
bare repository as its origin and a stand-in for `gh` on the path.

Each later stage is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| Move the lasting decisions of finished areas from `docs/rewrite/decisions.md` to `docs/adr/`, with the citations of them | Asked for. Agreed on 2026-12-11 as a task of its own, with a design session |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears |
