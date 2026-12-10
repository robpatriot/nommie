# Handover: where the work stands

Last updated 2026-12-10. This folder is temporary: delete it once the setup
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
| Back end: the API and sign-in (step 6) | `backend-stream.md` | Six pull requests and two parts of the seventh merged. Next: finished games, with four points to settle |
| Front end (step 7) | `frontend-stream.md` | Four steps of eight merged. Next: moves |
| AI players (step 8) | `ai-players-stream.md` | Waits for the simulator to compare two configurations |
| Simulator (step 8) | `simulator-stream.md` | Step 1 of 5 done. Next: the run on every core |
| Deployment (steps 9 to 11) | `deployment-stream.md` | Not started |
| Test speed | `test-speed.md` | Batches run at once; fewer whole games; storage tests trimmed; no compressed answers in the game tests; a game loaded in one round trip; the tests of the API parallel, but one. Next: a test AI player for one game service test, for determinism. The run is paced by the API's whole-game test; other levers open, each a decision to raise first |

Steps 1 to 5 of the build order (the skeleton, the streaming spike, the
engine, the AI player interface, storage) are finished.

Also in this folder: `environment.md` (the development machine, cloud
sessions and CI) and `parallel-streams.md` (what to settle before streams
resume).

## The order of work from here

Agreed on 2026-12-09. Parallel streams are paused: work is done in the
main checkout, one task at a time, on a branch from `origin/main`
(`CLAUDE.md`, "How we work"). The worktree `user-lobby-streams` was kept
by `scripts/worktree clean` because of a stale `.env`. If
`git worktree list` still names it, delete that file, then run
`scripts/worktree clean --dry-run user-lobby-streams` and, if it reports
nothing unexpected, the same without `--dry-run`.

The order, chosen so that each switch between back end and front end
comes only where a step needs the other:

1. Step 6, seventh pull request, third part: finished games.
2. Step 7, fifth step: moves.
3. Step 7, sixth step: pauses and the displayed moment.
4. Step 6, eighth pull request: settings and admin.
5. Step 6, ninth pull request: `just dev`, and the staging stack with
   Caddy.
6. Step 7, seventh step: setup, Game Over and the complete game in a
   browser, whose two-instance part runs on the staging stack.
7. Step 7, eighth step: the lobby lists, the history, settings, admin and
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
hooks, the format hook and `scripts/test`. Each later stage is built when
its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| Rules for the review loop: when the reviewer and test engineer run, what each receives, a cap of one or two rounds | The reviewer has been used on several real changes |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears |
