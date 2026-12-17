# Handover: where the work stands

Last updated 2026-12-17. This folder is temporary: delete it once the setup
stages below are finished.

## Read first

A new session reads this document, then the file of the track in hand
(below), which names the decisions and topic documents that track needs.
`docs/rewrite/decisions.md` is the authority on what to build: read the
decisions the track's file names, not the whole document. On reaching a
step, look in `docs/rewrite/open-items.md` for its undecided items.
`docs/game-rules.md` is the authority on the rules of play.

`docs/rewrite/v2-reference/` describes how the Rust version behaves. It is
background, not instruction: read a file when work reaches its area.

## Tracks

| Track | File | Where it stands |
|---|---|---|
| Back end: the API and sign-in (step 6) | `backend-stream.md` | Built, public staging last: merged and deployed. Left: the points open in `backend-stream.md` |
| Front end (step 7) | `frontend-stream.md` | All eight steps done, the guide last. Left: the points open in any step (`frontend-stream.md`) |
| AI players (step 8) | `ai-players-stream.md` | Reckoner is the default strong player; Strategist, Tactician and Heuristic are ported from v2 as personalities. Sampling card play is measured, worth 8 to 15 points, and goes into Reckoner as version 2.0. Next: sampling in Reckoner's card play, with a budget that keeps the longest decision within 50 ms |
| Sorting decisions into records | `decisions-to-adr.md` | Done for every area but the AI players, the front end, deployment, and the scope and goals |
| Simulator (step 8) | `simulator-stream.md` | First version complete. Further work only when a player is blocked for want of it |
| Deployment (steps 9 to 12) | `deployment-stream.md` | Local and public staging are built on Swarm, with the deploy script, the secrets and the file of differences production will use. The production host cannot be reached for now, so steps 9 to 11 are built on public staging and production is step 12. Step 9 is built: deploying a version by its tag, scripts that no longer delete images, publishing from CI and pulling, and removing the files of replaced builds. All but the last are proven on public staging; its proof is one more version deployed there (`deployment-stream.md`). Next: step 10's unit 1, the deployer started by hand (`deployment-stream.md`) |
| Test speed | `test-speed.md` | Three units on CI's e2e job are done, the integration tier plays one whole game, the `checks` job is split in two that run at once, the browser tests stay on two workers after ten CI runs, and the release tests run in parallel. Next: the release test's and the split's times on CI, then a Go cache that stays current (`test-speed.md`, "Open") |

Steps 1 to 5 of the build order (the skeleton, the streaming spike, the
engine, the AI player interface, storage) are finished.

Also in this folder: `environment.md` (the development machine, cloud
sessions and CI) and `parallel-streams.md` (what is open and not yet
proven about parallel streams).

## The order of work from here

A recommended order, not a required one: a task may be taken out of turn
unless it depends on one not yet done. Each switch between back end and
front end comes only where a step needs the other.

1. Step 9's last proof, then steps 10 and 11 on public staging, unit by
   unit (`deployment-stream.md`), each unit with its own design session.
2. Step 12, production, once the production host can be reached.

The AI players (step 8) depend on none of these and go on beside them:
the sampling player.

## Standing points

- **`main` is protected** by a ruleset on GitHub;
  `docs/development.md` records its settings.
- **Every decision made is recorded:** D-01 to D-51, with what is still
  undecided in `open-items.md`. `decisions.md` is edited in place until
  the rewrite has superseded v2; its opening says how its content is
  sorted before it is deleted. That sorting has begun, area by
  area (`decisions-to-adr.md`): a decision already sorted is gone from the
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

Each later stage is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| Move the lasting decisions of finished areas from `docs/rewrite/decisions.md` to `docs/adr/` | In hand: `decisions-to-adr.md` |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears. Done once, for what every session reads: the cleanup rules moved from `CLAUDE.md` to `docs/worktrees.md`, and this document cut to status and pointers. Then the track files were cut to their present state, the AI players' from about 17,000 tokens to 5,000, and the Go language server enabled (`environment.md`) |
