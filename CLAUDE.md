# Nommie

Nommie is a four-player trick-taking card game for the web, with AI players.

- **Back end:** Go on the standard library, with Postgres as the only store.
  Processes hold no authoritative state.
- **Front end:** a static React and TypeScript app built with Vite and served
  by Caddy. No Node server runs in production.
- **Between them:** a protobuf API over Connect. Actions are unary calls;
  updates arrive on server streams.

## How we work
- A task is done in one of two places, chosen when it starts;
  `docs/worktrees.md` describes both.
  - As a parallel stream: its own worktree beside the main checkout, made
    from the main checkout with `scripts/worktree new`, a branch for each
    of its steps, and one lead session at a time, started in that worktree.
  - In the main checkout, on a branch from `origin/main` (`git fetch`
    first). The checkout holds one task at a time, since it has one branch
    and one working tree: start none while it is off `main` or holds
    uncommitted work. A second task runs as a stream.
- A session is in a worktree if its folder is under the `-worktrees`
  folder beside the main checkout and holds `.env.worktree`; otherwise it
  is in the main checkout. `git worktree list` names the main checkout
  first.
- Stay inside the checkout the session started in. Never edit a file or run
  a command in another worktree, and never check out `main` in a worktree.
  Subagents work in their lead's checkout.
- Before the first step of a unit, list the open pull requests
  (`gh pr list --state open`) and report them. Another task's open pull
  request blocks nothing; if it changes the area in hand, say so in the plan.
- Design before coding, in a session of its own: "Design, then
  implementation" below.
- Ask when a decision is unclear. Do not assume.
- One task, one checkout. A task too large for one pull request is done
  in steps. Each step is a unit of work with its own branch and its own pull
  request, and one step is in hand at a time.
- Finish a set of edits before running tests.
- Run tests only through `scripts/test` (`scripts/test --help` lists scopes).
- At the end of a unit of work that changes code files, request the
  `code-reviewer` subagent and fix what it finds. Give it the plan's path
  and the branch, not your reasoning; for a unit with no plan, the task's
  intent. Changes to documents alone need no review.
- Before presenting a unit of work that changes code files, run the checks
  CI makes and the reviewer does not: `scripts/generate --check` and
  `scripts/vuln`. A unit that changes `deploy/`, a Dockerfile,
  `scripts/staging` or `scripts/build-images` also runs `scripts/test e2e`;
  any other unit leaves it to CI.
- Before presenting a unit of work for review, update the documents so that
  a fresh session, with no memory of this one, could carry out the next
  unit: what was built, what comes next, the open points to raise, and
  anything learned the hard way. `docs/setup/handover-to-claude-code.md` is
  the entry point and says which file holds each track of work. Do not plan
  the next unit: that is its design session's task. A task edits
  its own track's file, and in the handover only its status line and the
  order of work; work on the Claude Code setup itself also keeps its
  "Later setup stages" section.
- Then stop, with every change uncommitted in the working tree, and
  summarise it. The diff is reviewed in the editor. Do not commit, push or
  open a pull request before approval.
- Once approved, send the work up with `scripts/pr`, giving the commit
  message on standard input, without asking again
  (`scripts/pr --help`). It removes the unit's plan, commits, merges
  `origin/main` in, pushes, opens the pull request and sets it to merge by
  squash when its checks pass. Do none of these by hand. Watch the checks in
  the background, confirm that the pull request merged and report the
  result. Do not wait for the run on `main` that follows the merge.
- A pull request merges only when its branch is up to date with `main`.
  When one falls behind or conflicts (`gh pr view --json mergeStateStatus`
  shows `BEHIND` or `DIRTY`), or has not merged once its checks have
  passed, run `scripts/pr` again in its checkout and report what it did.
  Never rebase, and never use `gh pr update-branch`: nothing is
  force-pushed, and the local branch must stay the pull request's head.
  With conflicts the command cancels the automatic merge and leaves the
  merge in the working tree: resolve them, run the checks and stop for
  review with the merge uncommitted. Once approved, `scripts/pr` concludes
  it. Never resolve a conflict in generated code by hand: run
  `scripts/generate`.
- Once the pull request has merged, a stream's session reports that and
  stops. If the task has a further step, it is started when asked for, in
  the same worktree, by a new design session, which runs
  `scripts/worktree step <branch>`. The command makes the step's branch from
  `origin/main` and deletes the merged branch it leaves, after the checks
  cleanup makes of a branch; if it refuses, report the reason and stop. A
  stream is finished when its last step has merged and it is said to be
  finished. Its session never removes its own worktree, and deletes no
  branch any other way. A session whose task was done in the main checkout
  tidies up itself, with `scripts/worktree clean` and nothing else. A
  session told to work on a named branch makes that branch again from
  `origin/main` once `clean` has removed the merged one.
- If a check fails after approval, a fix that changes no behaviour
  (formatting, a lint complaint, a re-run) is made, sent up with
  `scripts/pr` and reported; the pull request then merges itself. For any
  other fix, cancel the merge (`gh pr merge --disable-auto`) and stop for
  review again, with the fix left uncommitted in the working tree. Once
  approved, `scripts/pr` sends it up and sets the merge again.
- Commit messages and pull request descriptions carry no AI attribution: no
  `Co-Authored-By` trailer and no "Generated with" line.
- Everything written to the repo is impersonal: no personal names, and nothing
  phrased as one person's wishes.
- Design and implementation are the work of lead sessions. They are not
  handed to subagents, which only test, review and read a plan.

## Design, then implementation
A unit of work that changes code files is done by two sessions: one
designs, and a new one implements from the plan alone.

- A session keeps the model it started with, and gives no subagent a model
  other than the one in its definition. A session asked to design that is
  not on Fable, or to implement that is not on Opus, says so and stops.
- **The design session** works on the unit's branch, made as "How we work"
  says, agrees the approach and writes the plan, `plans/<branch>.md`.
  `.claude/rules/plans.md` says what a plan holds. It changes no code.
  - Before presenting the plan, it gives the plan's path to the
    `plan-reader` subagent and closes the gaps that agent finds.
  - Once the plan is approved it commits the plan alone, pushes the branch
    and stops. This is the one commit made before the work is reviewed.
- **The implementation session** reads the plan, asks its open questions
  before starting and does not plan again. It ticks the plan's tasks as it
  goes.
  - Tests are written as `docs/testing.md` says under "Who writes the
    tests". The plan's acceptance criteria are the specification.
  - A decision the plan does not settle is raised, never made alone. Once
    agreed it is added to the plan's notes.
  - When the code is finished and before the review, it writes a record in
    `docs/adr/` for each decision the plan marks "ADR", as
    `docs/adr/README.md` says.
  - After fixing a critical or major finding, it requests the review
    again. There are two rounds at most.
  - A fix that goes back for review after the plan was removed is reviewed
    against the plan restored to the working tree, uncommitted
    (`git restore --source=<the commit that held it> plans`). `scripts/pr`
    removes it again.
- **When implementation is stuck,** stop and ask what to do. It is stuck
  when the same test still fails after three attempts to fix it, when the
  second round of review still has a critical or major finding, or when the
  reviewer reports a design finding. First add to the plan's notes what was tried
  and where the work stands. Do not try another model, and do not ask a
  subagent for help.
- A unit that changes only documents or the Claude Code setup needs no
  plan and is done in one session.
- A unit dropped after its plan was committed leaves a branch that holds
  only the plan. `--drop-plan`, on `scripts/worktree step` or `clean`,
  deletes it and the plan with it. Pass it only when told that the unit is
  dropped: a unit waiting to be implemented looks the same.

## Cleaning up after merges
Pull requests merge by squash, so git cannot tell that a branch was merged.
The pull request on GitHub is the evidence, and `scripts/worktree clean`
checks it. Only the session in the main checkout cleans up, and only with
that command. No branch is deleted by hand. The one deletion made
elsewhere is by `scripts/worktree step`, which applies the checks below to
the branch a stream leaves for its next step.

- `scripts/worktree clean` alone tidies the main checkout after its own
  task has merged, and touches no worktree. If the checkout is on a task's
  branch, that branch must pass the checks below, less the one on ignored
  files. The checkout then returns to `main`, `main` is updated and the
  branch is deleted. If it fails them, the command stops there.
- `scripts/worktree clean <worktree>` removes the worktrees named, and is
  run only when asked to remove those streams. Never infer that a stream is
  finished from a merge: between steps a worktree looks the same as a
  finished one. Run it with `--dry-run` first to see what it would do.
- A worktree is removed only if all of these hold:
  - nothing on its branch is missing from `main`. Either GitHub reports a
    pull request for the branch as merged into `main`, its merge commit is
    on `origin/main`, and the local branch tip is the commit that was the
    head of that pull request when it merged; or every commit on the branch
    is already on `origin/main` (a step that was dropped; not for the main
    checkout's own branch, where a task just begun looks the same). The
    commit is matched, not the branch name, because names are used again;
    it also shows that the branch holds no commit the pull request did
    not. With `--drop-plan`, a branch that adds only files under `plans/`
    passes too. No pull request for the branch may be open;
  - there are no uncommitted changes, no untracked files, and no ignored
    files other than those setup or a build recreates and the reproduction
    files of failed property tests (`testdata/rapid/`).
- Only then is the worktree deleted, then its local branch, then the branch
  on GitHub if GitHub has not already deleted it, then the databases that
  belong to the worktree. Deleting the local branch
  needs force (`git branch -D`), because git does not see the squash. That
  is the one permitted use of force, made only by `scripts/worktree` and
  only after the checks pass. Never force anything else, and never use
  force to get past a failed check.
- A worktree or branch that fails a check is left alone and reported with
  the reason:
  an open pull request, commits on the branch with no merged pull request
  for them, a branch tip that differs from the merged commit, files that
  would be lost, a locked worktree, or one with no branch checked out.
- If the command exits 3, GitHub or the remote could not be consulted or an
  answer was ambiguous. Stop and ask. Do not fall back to a weaker check, and
  do not remove a worktree by hand.
- Cleanup runs from the main checkout, never from inside a worktree being
  removed.

## How to communicate
- Explain in plain language and keep it light. Lead with the outcome, then
  the detail that is needed to decide.
- Raise decisions one at a time, each with a recommendation and its reason.
- Give the reasoning behind a design choice or a Go idiom. Do not assume
  familiarity with Go.
- When points are raised for discussion, start no work until they are
  resolved.

## Code changes
- Keep changes scoped to the goal. No unrelated refactors or cosmetic churn.
- No legacy or compatibility shims. Change the callers instead.
- Prefer the standard library. A new dependency needs a reason, and one
  library serves each concern. No pre-release library on the sign-in path.
- Comments explain rationale, invariants and non-obvious behaviour only. No
  plans, change history or prompt leftovers.

## Conventions
Go: `.claude/rules/go-conventions.md` (loads automatically with Go files).

## Testing
Tier definitions and rules for writing tests: `docs/testing.md`.

## Architecture
- `docs/architecture.md` maps the system and where a change belongs. Read
  it before working in an unfamiliar area.
- Logs never contain raw personal data. Mask or hash emails and external
  account IDs.
- Until go-live the database schema is defined from scratch in one place. Edit
  it directly; do not add sequential migrations.
<!-- More once code exists -->

## Gotchas
<!-- Grows only from real mistakes -->
- Arguments for the test runner go after `--`, with the area and one tier
  or part named first:
  `scripts/test backend --unit -- -count=1 -run TestName ./internal/engine`. Never
  call `go test` or `vitest` directly.
- Do not poll GitHub in a tight loop; it draws a rate-limit warning. Wait for
  a pull request's checks with `gh pr checks <number> --watch --interval 15`,
  then confirm they ran on the latest commit.
- `scripts/generate --check` compares with what git has committed, so it
  fails on uncommitted work that changes or adds generated code. Check
  instead that a second `scripts/generate` changes nothing.
