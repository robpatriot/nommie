# Stage 1 brief: AI working setup for the rewrite

## Purpose

I am about to rewrite an existing, working web application (front end and back end) from Rust to Go. Before any rewrite code is written, I want the Claude Code working setup built and in place, so the rewrite is done under the rules and process described here.

This brief covers stage 1 only. It is the part of the setup that does not depend on any rewrite code existing. Later stages will be briefed separately.

My decisions about what changes in the rewrite (including Rust to Go) already exist in a unified rewrite decisions file. I don't believe that's relevant for this stage of this activity. If you believe it would be helpful, stop and explain why.

## How to work

1. Plan before building. Propose the file layout and the contents of each file, and wait for my approval before writing.
2. Ask me questions where my decisions are unclear. Do not fill gaps with assumptions.
3. Do not write any application code in this stage.
4. Check the current Claude Code documentation for exact file formats, frontmatter fields, hook event names and import syntax. Do not rely on memory for these, as they change.
5. Keep every file lean. If a line would not change Claude's behaviour, leave it out.

## Design principles (already decided)

- The setup is layers of context and control around the code, not one large instruction file.
- Planning, design and implementation happen in the main session, because they need the running conversation and my judgement. There are no architect, product owner or engineer subagents. Architecture and product thinking are done in planning sessions, and where a procedure repeats, a skill.
- Subagents exist only where they add value through context isolation, restricted tools or an independent view. The first two are a code reviewer and a test engineer. An explorer and a security or dependency auditor may follow later.
- Knowledge lives once. Conventions, test commands and similar facts sit in a single file or script, and every consumer carries only a pointer. Nothing is duplicated between CLAUDE.md, rules files and agent definitions.
- Where something can be an executable script rather than prose, make it a script. Agents should be told to run one command, not follow a description of one.
- Markdown instructions are advisory. Anything that must always happen belongs in a hook.
- Subagents may not automatically see CLAUDE.md. Do not rely on that. Each agent definition must explicitly name the files it must read first. Verify the actual behaviour in Claude Code and tell me what you find.
- Cost matters. Keep subagents few and sharply scoped, give them narrow tool access, write precise descriptions so they trigger only when needed, and choose the model per role: the strongest model for review and design, cheaper models for mechanical work. Keep command output terse.

## Stage 1 deliverables

### 1. Lean CLAUDE.md (skeleton)

Apply this test to every line: would Claude get this wrong without being told? If it can be read from the code or inferred from the stack, leave it out. Target well under 150 lines, readable in a couple of minutes. Use imports to pull in other files so CLAUDE.md stays an index.

Include:

- A short description of the project and its shape: Go back end, front end, how they communicate. Take this from the rewrite decisions file.
- The working method: plan before coding, finish a set of edits before running tests, request the reviewer at the end of a unit of work.
- A rule about the old code: the existing Rust implementation is reference for behaviour to preserve, not a style to copy. Do not translate it line by line. Where behaviour is unclear, ask me.
- The Go conventions I have already decided (layout, error handling, naming), held in a separate conventions file and imported, not written inline. Take these from the rewrite decisions file, and ask me about anything missing.
- A placeholder section for architecture decisions, to be filled once code exists.
- A "Gotchas" section, empty for now. It grows only from real mistakes, never from speculation.
- A pointer to the testing doc and test script (see below).

Leave out anything a formatter or linter enforces, tutorials, and anything that changes weekly.

### 2. Folder structure

Create the empty structure for:

- the agents folder for subagent definitions
- a rules folder for path specific rules files, if the current Claude Code version supports it
- a docs location for the testing doc and the conventions file

Describe what each location is for in one line. Do not create content that is not needed yet.

### 3. Conventions file

One file holding the Go conventions, referenced by CLAUDE.md and, later, by the reviewer. This is the single home for coding standards.

### 4. Testing doc and test script stub

The testing doc is one short page describing the test scopes, one line each. The test script is a stub for now. It defines the interface but is not yet wired to real tests, because no code exists.

Design for the script (build the interface and help output now, wire it up in a later stage):

- One entry point owns all knowledge of how to run tests.
- Scopes are area (front end, back end, all) combined with tier (unit, integration, end to end), plus pass through of extra arguments to the underlying runner so a single file or test name can be targeted.
- With no arguments it runs the fast tier only: unit tests across both areas. Integration and end to end tiers require explicit flags.
- Output is terse. On success, a single line summary. On failure, only the failing tests and their errors, not the full log.
- The exit code is honest: zero for pass, non zero for fail.
- It has a help option listing the scopes, so agents can discover them.

### 5. Code reviewer subagent definition

Read only tools, plus the ability to run the test script. Strongest available model. The description must be precise so that it triggers only at the end of a unit of work, or when I ask.

Its instructions must follow these principles:

1. Give it the spec or intent and the diff, not the author's reasoning, so its judgement is independent.
2. Be adversarial on purpose. Assume there are bugs and look for them rather than confirming the work is fine.
3. Use a fixed output: findings ranked by severity, each with a file and line reference, the reason, and a suggested fix. Do not rewrite code. No praise padding.
4. Set a bar for what to flag. Correctness, missed edge cases, code duplication, and convention breaches matter. Style issues that a formatter handles do not.
5. Require evidence. Every finding points at specific code, and the reviewer runs the tests rather than guessing about them.
6. State explicitly that "no significant issues" is an acceptable answer, so it does not invent problems.

The reviewer reads the conventions file by explicit path. It does not carry its own copy of the conventions.

### 6. Hooks (cheap, mechanical only)

Propose per edit hooks limited to formatting and, where fast, a linter or type check on the changed file. Do not wire anything that needs real code yet. Propose it and wait for approval.

## Explicitly deferred (do not build in stage 1)

These depend on code existing, or on first seeing the earlier stages run:

- The real test commands and wiring the test script to actual tests
- The Stop hook quality gate. Design note for later: it fires when a turn finishes, runs the fast scope, and feeds failures back so Claude keeps working. It should run only when relevant files changed, scope by area according to what changed, and include a loop limit using the flag Claude Code passes when a stop hook is already continuing, so it reports rather than spinning when it cannot fix the failures.
- The architecture section of CLAUDE.md
- The test engineer subagent. Design note for later: it works from the spec and public interfaces rather than the implementation, writes and runs tests, and reports failures without fixing the code. Its judgement of test quality (coverage, assertions) lives only in its own file. Knowledge of how to run tests stays in the shared script.
- The gotchas list
- Rules for the adversarial loop: when the reviewer and test engineer are called, what they receive, how many rounds are allowed (cap at one or two) and who decides to stop
- Git workflow, permissions and sandboxing, cost tuning from real usage, MCP connections, skills, an explorer or auditor subagent, and testing the setup itself

## Done means

- I have reviewed and approved the layout and each file.
- CLAUDE.md is lean, imports rather than duplicates, and contains no speculative content.
- The reviewer definition exists and I can invoke it manually.
- The test script stub exists with its help output and the testing doc matches it.
- You have told me what you verified about how subagents see CLAUDE.md, and anything in this brief that the current Claude Code version does differently.
- Nothing has been written that belongs to a deferred item.
