# Handover: where the work stands

This folder is temporary: delete it once the setup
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
| Back end: the API and sign-in (step 6) | `backend-stream.md` | Built. Left: the points open in `backend-stream.md` |
| Front end (step 7) | `frontend-stream.md` | Built. Left: the points open in `frontend-stream.md` |
| AI players (step 8) | `docs/future-ideas-ai.md` | Paused after Reckoner 2.0, which samples its card play, about 17 points stronger than 1.0. Its decisions are sorted into records. The file holds what next, for when the work resumes |
| Sorting decisions into records | `decisions-to-adr.md` | Done for every area but deployment, and the scope and goals |
| Simulator (step 8) | `simulator-stream.md` | Nothing planned until a player is blocked for want of it |
| Deployment (steps 9 to 12) | `deployment-stream.md` | The production host cannot be reached for now, so steps 9 to 11 are built on public staging and production is step 12. Steps 9 and 10 are finished. Step 11's first three units, refusing a page that is too old, the reload prompt for a page that still works and the check of the removal rule, are built. Next: step 11's proof on public staging, a deploy while a game is in play |
| Monitoring | `monitoring-stream.md` | Discussed, nothing built. Next: the design of its first unit, logs into Loki |
| Test speed | `test-speed.md` | Next: the release test's and the split's times on CI, then a Go cache that stays current (`test-speed.md`, "Open") |

Also in this folder: `environment.md` (the development machine, cloud
sessions and CI) and `parallel-streams.md` (what is open and not yet
proven about parallel streams).

## The order of work from here

A recommended order, not a required one: a task may be taken out of turn
unless it depends on one not yet done. Each switch between back end and
front end comes only where a step needs the other.

1. Step 11, on public staging, unit by unit
   (`deployment-stream.md`), each unit with its own design session.
2. Step 12, production, once the production host can be reached.

The AI players (step 8) are paused; they depend on none of these.
Monitoring, in its own worktree, depends on none of these either.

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

Stages 1 and 2 are built (`CLAUDE.md`, `.claude/rules/`). Each later stage
is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| Move the lasting decisions of finished areas from `docs/rewrite/decisions.md` to `docs/adr/` | In hand: `decisions-to-adr.md` |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears. |
