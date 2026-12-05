# Handover: state of the Claude Code setup

Last updated 2026-12-05. This folder is temporary: delete it once the setup
stages below are finished.

## Read first

A new session reads this document, then:

1. `docs/rewrite/decisions.md`: the authority on what to build. Read the
   build order (D-51) and the decisions for the step in hand; for step 5
   those are D-15 to D-17 and D-38.
2. `docs/rewrite/open-items.md`: the eight items not yet decided, each
   waiting for a later step. O-30 to O-32 are questions with options to
   weigh; O-33 to O-37 are smaller points to settle or confirm while
   building. On reaching a step, look there for its items.
3. `docs/rewrite/v2-reference/`: how the Rust version behaves. Background,
   not instruction. Read a file when work reaches its area; step 8
   needs `v2-behaviour-ai.md`.
4. `docs/game-rules.md` and `docs/testing.md`.

## Where things stand

- **The application code is the skeleton, the engine and a random AI player:**
  - `internal/engine`: the rules of play and of the table, from the lobby to
    the final scores;
  - `internal/ai`: the AI player interface and one player that chooses at
    random;
  - the Go module, `cmd/server` with the liveness endpoint, and a `justfile`;
  - `web/`, an empty front-end project with one placeholder page and its test;
  - `scripts/lint`, which covers both and checks the paths named in the
    agent documentation; `scripts/vuln`, the vulnerability checks;
  - `.github/workflows/ci.yml`, which runs those scripts and `scripts/test`
    on every pull request and every push to `main`;
  - `.github/dependabot.yml`, the weekly dependency update pull requests.
- **`main` is protected** by a ruleset on GitHub; D-46 records its settings.
- **The rewrite decisions are complete:** D-01 to D-51 in
  `docs/rewrite/decisions.md`, with eight items open in
  `docs/rewrite/open-items.md`. `decisions.md` stays as it is, edited in
  place, until the rewrite has superseded v2; its opening says how its
  content is sorted before it is deleted. The files in `docs/rewrite/v2-reference/` are
  background; read each one when work reaches its area, not up front.
- **Stage 1 of the setup is built and tested in a live session:**
  - `CLAUDE.md` and the rules in `.claude/rules/`;
  - the `code-reviewer` subagent, whose Bash is limited by a guard hook to
    `scripts/test`, `scripts/lint` and read-only git;
  - the `test-engineer` subagent, which writes tests from a specification
    and the public interface. One hook limits its Bash to the reviewer's
    commands plus `go doc`; another lets it write test files only;
  - a hook that formats every edited file: `gofmt` for Go, and Prettier for
    files under `web/`, which needs `pnpm install` to have been run there;
  - `scripts/test`, wired for the unit tier of both areas; the integration and
    end-to-end tiers exit 3 ("not wired yet") until tests of that kind exist;
  - `docs/testing.md`.
- `stage-1-claude-setup-brief.md` records the design principles behind the
  setup. Its deliverables are done. Its "explicitly deferred" list is replaced
  by the table below.

## Next steps, in order

Steps 1 and 2 of the build order (D-51) are finished: the skeleton, and the
streaming spike, whose findings are in D-07, D-19, D-21 and D-39. The spike's
code is on the unmerged branch `spike-streaming`; delete that branch once the
real streams exist (step 6).

Step 3, the engine (D-12 to D-14, D-40), is finished. `internal/engine` holds
cards, seats and the deterministic deal; the lobby, with `ApplyTable` for
changes to who is at the table, before and after the start; the phases from
bidding to finished, with `Apply` for moves in the card game, its events and
rule errors; scoring; the legal actions for the seat to act; leaving a started
game, after which an AI plays the seat for its owner, taking the seat back, the
host role passing on, and the abandoned phase; and `ViewFor`, the only way a
game leaves the package. Lint rules limit what the package may import and
check that every switch over its sealed types is complete.
`docs/game-rules.md` is the specification of play; D-22 to D-25 specify the
table. The check that keeps server packages from implementing rules (D-12)
is not built: add it with the first server package (step 5). `internal/ai` is
not covered by one.

Step 4, the AI player interface and a random player (D-30), is finished.
`internal/ai` holds the `Player` interface, with one method for each kind of
decision; the random player; the personalities and difficulties a host may
choose (one personality, `random`, and three difficulties that do not yet
differ); the default player; and `TakeTurn`, which makes the move of the AI
player whose turn it is. `TakeTurn` gives the player only its seat's view,
derives a seed for each decision from the game's seed, and plays the first
legal move in place of a faulty player's (D-32). The server and the simulator
are to call it and not the players.

1. **Storage and transactions** (step 5 of D-51): schema, loader, the
   one-move transaction. No plan has been proposed.

### Deployment comes in three stages

The build order now ends with three deployment steps (D-47, D-51): step 9
deploys one backend by a script run on the host, and the first version goes
live there; step 10 makes deployment automatic; step 11 adds rolling updates
and the second backend instance in production. Steps 10 and 11 are learning
goals. How each works is open (O-31, O-32) and is decided when its step is
reached.

What must stay compatible across a deploy is decided (D-47): the frontend
is published to a Docker volume by a one-shot step, last in a deploy and
first in a rollback; old pages keep working unless a change raises the
compatibility number; an open page is prompted to reload when the published
build differs from its own; a migration removes something only one deploy
after the backend stopped using it, which CI checks; a rollback goes back
one deploy and never reverses a migration. The volume and the publish step
belong to step 9, with two rules of their own: a build's files are removed
once it has been replaced for 30 days, and a page that finds one of its
files missing asks the user to reload. The rest belongs to step 11.

Until step 11, build to the scaling rules (D-09) and build graceful shutdown
(D-21), but build nothing else for the later stages. The test against two
backend instances stays in step 6.

The work:
- can rely on these tools, present on the development machine as of
  2026-12-04: Go 1.27, Node 26 (through `nvm`), pnpm 12, `just` 1.21,
  `buf`, `psql` 16, `gh`, `golangci-lint` 2.15, Playwright's Chromium with
  its system libraries, and Docker 29 with Compose (Docker works only while
  Docker Desktop is running on the host; D-44 runs Postgres in Docker);
- has no `sqlc`, `goose` or Caddy installed; D-44 pins the generators
  through Go's `tool` directive, so they may need no separate install.

### Step 8: a proposed plan, not approved

The plan below was proposed when all of the AI work was step 4, before
`internal/ai` existed. It is not approved. Discuss it when step 8 is
reached, do not start work on it, and expect it to change.

O-30 is to be decided with the simulator's results in hand and after playing
against the candidates, so the proposed order is the measuring tool, then one
good player, then candidates.

1. **Simulator.** `cmd/simulator` as D-31 describes, with a second simple
   reference player to measure against beside the random one: the basic rules
   of v2's Heuristic player.
2. **Toolkit and memory.** The shared calculations of D-30, one copy, and
   memory as a pure function of the trick history, a level and a seed.
3. **The core player.** One card-counting player built only from the
   toolkit, every tunable number in a named settings struct. The simulator
   shows it beating both reference players.
4. **Personalities and difficulty.** Candidate personalities as settings plus
   a few behaviours each; style measures in the simulator (how often each
   bids high, chooses trump, leads trumps); then O-30 is decided and the
   medium and weak memory levels are set by measurement.

Proposed with it, equally undecided:

- Do not port v2's three main players. The toolkit keeps their calculations;
  the two reference players are the benchmark.
- The simulator applies every AI output through the engine and reports an
  illegal move as a fault; the server needs the same guard (D-32).

## Later setup stages

Each is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| Rules for the review loop: when the reviewer and test engineer run, what each receives, a cap of one or two rounds | The reviewer has been used on several real changes |
| Worktrees for parallel agents | Two agents are actually wanted at once |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears |
| Architecture and gotchas sections of `CLAUDE.md` | Real code and real mistakes exist to record |

## How changes land

- Follow "How we work" in `CLAUDE.md`.
- After approval, commit on the task's branch, push it and open a pull
  request. Watch the checks with the GitHub command-line tool and merge by
  squash once they pass (D-46).
- Pushing needs the session to see a loaded SSH agent: start the agent and add
  the key in a shell, then launch the editor from that shell. The GitHub
  command-line tool is installed and signed in.

## Choices made while building stage 1

These differ from the brief, for the reasons given.

- **The Go conventions live in `.claude/rules/go-conventions.md`,** scoped to
  Go files, not in `docs/`. They load only when Go files are touched.
- **`CLAUDE.md` uses plain path pointers, not `@` imports.** An import loads
  in full in every session, so it saves no context.
- **The reviewer reads uncommitted work** (`git status` and `git diff main`),
  because review happens before the commit.
- **Rules that apply only during the rewrite are in `.claude/rules/rewrite.md`,**
  so that deleting one file removes them.

## Facts checked against the Claude Code documentation

Checked on 2026-12-03 with version 2.1.335. Check again before relying on them.

- Custom subagents load `CLAUDE.md` and the rules files. The built-in Explore
  and Plan agents do not.
- A rules file with a `paths` field loads only when a matching file is read or
  edited. Without it, the file loads in every session.
- A subagent's `tools` field takes bare tool names. Limiting Bash to specific
  commands needs a `PreToolUse` hook in the agent's definition.
- A `PostToolUse` hook that exits 2 sends its error output back to Claude.
- A new agent file became usable within the same session, but not at once:
  the first attempt to call it, moments after it was written, failed.

## Things to carry forward

- Who writes which tests: the test engineer writes every test that comes from
  a specification, worked examples and properties alike. The main session
  writes only tests of what no specification mentions, such as "a view is a
  copy" or a pinned format. After each run of the test engineer, plant faults
  in the code one at a time and confirm its tests catch them; this has found
  a gap once.

- Tests do not check how an AI player chooses its moves, or that it plays as
  its description says. They check what the game depends on: every move is
  legal, a game replays identically, and a faulty player cannot stop a game.
  How well or in what style a player plays is judged with the simulator and
  by playing against it (D-31).

- Whole-game tests outside the engine run under the race detector, which
  makes them several times slower. In `internal/ai`, comparing every state of
  a game, or trying every legal action at every turn, over a hundred generated
  games took the package from 2 seconds to 16. Such checks run over a few
  fixed seeds there; the cheap properties still use generated games.
- Every property test runs 25 generated cases, set in `scripts/test`
  (`docs/testing.md`). `go test` passes a flag it does not know to the test
  program only when the flag follows the packages, and a package that does
  not import `rapid` rejects its flags; the script handles both.

- The test engineer was tried once before use, on the engine's cards and deal
  with a wrong hand size planted. It reported the fault with the sentence of
  the rules it broke and left the code alone. It may read the code (it is told
  not to derive expected values from it); its Go tests go in the external test
  package, so they can call only the public interface.
- The test engineer's hooks block direct edits and commands only. A test it
  writes still runs with full access, and it can edit existing test files.
  After each run, check `git status` and the diff: nothing but new test files
  should have changed.
- Both subagents pass runner arguments through `scripts/test`. The Bash guard
  lets through only flags that select or repeat tests, because others write
  files or run programs.

- No Stop hook runs the tests when a turn ends. A turn can end with a task
  half done, when failing tests are expected. The reviewer runs the tests and
  the linters on every finished unit of work, and CI gates `main`.
  Reconsider only if work is seen being presented with failing tests.
- Explain the reasoning when building the container and deployment setup
  (D-47), and again for automatic deployment and rolling updates.
  Understanding it is a goal, not only having it work.
- The reviewer has been run on a planted test and on the skeleton branches.
  It stayed within its limits and found real faults. Its instructions were
  changed once, to make running the tests and the linters a precondition of
  every review.
