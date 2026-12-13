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
| Back end: the API and sign-in (step 6) | `backend-stream.md` | Eight pull requests and the ninth's first unit, `just dev`, merged. Next: the ninth's second unit, the staging stack, on Swarm |
| Front end (step 7) | `frontend-stream.md` | Six steps of eight done. Next: setup and Game Over, whose two-instance test runs on the staging stack |
| AI players (step 8) | `ai-players-stream.md` | The simulator can now compare two configurations, so the stream restarts. Next: calibrate the rule player's bids from the bid tables (`simulator-stream.md`) |
| Simulator (step 8) | `simulator-stream.md` | First version complete. Further work only when a player is blocked for want of it |
| Deployment (steps 9 to 11) | `deployment-stream.md` | The Swarm spike passed, with one check left for production (callers' addresses). Everything stays on the development machine until settled; production is a later, separate step. Next: the back end's staging stack |
| Test speed | `test-speed.md` | A full integration run takes about 19 seconds on the development machine, paced by the API's whole-game test. Next: a test AI player for one game service test, for determinism. Other levers are each a decision to raise first |

Steps 1 to 5 of the build order (the skeleton, the streaming spike, the
engine, the AI player interface, storage) are finished.

Also in this folder: `environment.md` (the development machine, cloud
sessions and CI) and `parallel-streams.md` (what is open and not yet
proven about parallel streams).

## The order of work from here

A recommended order, not a required one: a task may be taken out of turn
unless it depends on one not yet done. Each switch between back end and
front end comes only where a step needs the other.

1. Step 6, ninth pull request, second unit: the staging stack, on Swarm,
   designed from the spike's findings and its files on the branch
   `spike-swarm` (`deployment-stream.md`).
2. Step 7, seventh step: setup, Game Over and the complete game in a
   browser, whose two-instance part runs on the staging stack.
3. Step 7, eighth step: the lobby lists, the history, settings, admin and
   the guide.

The AI players (step 8) depend on none of these and go on beside them.

## Standing points

- **`main` is protected** by a ruleset on GitHub;
  `docs/development.md` records its settings.
- **Every decision made is recorded:** D-01 to D-51, with what is still
  undecided in `open-items.md`. `decisions.md` is edited in place until
  the rewrite has superseded v2; its opening says how its content is
  sorted before it is deleted. That sorting has begun, area by
  area ("Later setup stages"): a decision already moved is one line
  naming the records and documents that hold it.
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

Stage 2 is built and in use: a design session on Fable that ends with a
plan, an implementation session on Opus that works from it, the
`plan-reader` subagent, the review against the plan with its cap of two
rounds, and the records in `docs/adr/` (`CLAUDE.md`, "Design, then
implementation"). Several units have now gone through it, so the look back
agreed for after the first few is due: whether plans were enough to
implement from, whether the test engineer's tests cover the acceptance
criteria on Sonnet or it should move to Opus, and whether the limits that
define "stuck" are right.

`scripts/worktree` has no automated tests. Its handling of a dropped
unit's plan (`--drop-plan`) was checked by hand, in a scratch clone with a
bare repository as its origin and a stand-in for `gh` on the path.

Each later stage is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| Move the lasting decisions of finished areas from `docs/rewrite/decisions.md` to `docs/adr/`, with the citations of them | In hand, one area to a pull request, each a documents-only unit. Done: the engine and storage (D-12 to D-17), as records 5 to 12 and `docs/storage.md`; the API, connections and sign-in (D-10, D-11, D-18 to D-21), as records 13 to 20; the architecture (D-03 to D-09, less D-06), as records 21 to 26; the process (D-43 to D-46), as records 27 to 29 and `docs/development.md`. D-06 is untouched: Caddy is not yet in the repository, and a record describes what was built, so it moves with the deployment decisions once the staging stack exists. Every area that was finished has now moved. Next: the rest, each when its area is finished: the lifecycle and the lobby (D-22 to D-29), the AI players (D-30 to D-32), the front end (D-33 to D-37), testing (D-38 to D-42), deployment (D-06, D-47 to D-51), and the scope and goals (D-01, D-02 and the opening). Ask which is finished before starting one. The pattern: sort every paragraph of a decision as the opening of `decisions.md` says. One record for each lasting choice, not for each decision, written from the code as built and citing no decision; a reason that was a comparison with v2 is restated in plain words. Behaviour goes to a topic document only where none already says it. What is not yet built stays under the decision's heading. The heading keeps one line naming where the rest went, so the number and its citations still work until the file is deleted. Leave citations elsewhere to the stubs; `.claude/rules/rewrite.md` names no decision to read. A citation elsewhere that names a numbered rule of a moved decision loses the rule's number. Show the sorting, paragraph by paragraph, in the summary for review |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears |
