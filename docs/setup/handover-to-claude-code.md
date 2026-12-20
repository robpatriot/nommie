# Handover: where the work stands

This folder is temporary: delete it once the setup
stages below are finished.

## Read first

A new session reads this document, then the file of the track in hand
(below), which names the decisions and topic documents that track needs.
What to build is recorded in `docs/adr/` and the topic documents under
`docs/`; read the records and documents the track's file names.
`docs/game-rules.md` is the authority on the rules of play.

`docs/rewrite/v2-reference/` describes how the Rust version behaves. It is
background, not instruction: read a file when work reaches its area.

## Tracks

| Track | File | Where it stands |
|---|---|---|
| Back end: the API and sign-in (step 6) | `backend-stream.md` | Built. Left: the points open in `backend-stream.md` |
| Front end (step 7) | `frontend-stream.md` | Built. Left: the points open in `frontend-stream.md` |
| AI players (step 8) | `docs/future-ideas-ai.md` | Paused after Reckoner 2.0, which samples its card play, about 17 points stronger than 1.0. Its decisions are sorted into records. The file holds what next, for when the work resumes |
| Simulator (step 8) | `simulator-stream.md` | Nothing planned until a player is blocked for want of it |
| Deployment (steps 9 to 13) | `deployment-stream.md` | Steps 9 to 12 are finished, built on public staging because the production host cannot be reached for now; production is step 13. Next, in an order settled when the work starts: Caddy taking a new Caddyfile by reload, a unit of its own that reinstates a skipped deploy test, and improvements to the deployment process from "Ideas" in `deployment-stream.md` |
| Monitoring | `monitoring-stream.md` | Logs into Loki built (`docs/monitoring.md`) and running on public staging; Grafana on local staging. Next: the design of Grafana on public environments |
| Test speed | `test-speed.md` | Next: the CI times of `backend-tests` and `lint` from a warm Go cache, then the monitoring tests (`test-speed.md`) |

Also in this folder: `environment.md` (the development machine, cloud
sessions and CI) and `parallel-streams.md` (what is open and not yet
proven about parallel streams).

## The order of work from here

A recommended order, not a required one: a task may be taken out of turn
unless it depends on one not yet done. Each switch between back end and
front end comes only where a step needs the other.

1. Caddy taking a new Caddyfile by reload, and improvements to the
   deployment process from "Ideas", in an order settled when the work
   starts (`deployment-stream.md`).
2. Step 13, production, once the production host can be reached.

The AI players (step 8) are paused; they depend on none of these.
Monitoring, in its own worktree, depends on none of these either.

## Standing points

- **`main` is protected** by a ruleset on GitHub;
  `docs/development.md` records its settings.
- **Decisions are recorded** in `docs/adr/` (lasting choices) and in the
  topic documents under `docs/`.
- **Nothing permanent cites a decision.** Code, configuration and the
  permanent documents name no decision or open item;
  `.claude/rules/rewrite.md` holds the rule.

## Later setup stages

Stages 1 and 2 are built (`CLAUDE.md`, `.claude/rules/`). Each later stage
is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears. |
