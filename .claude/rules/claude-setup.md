---
paths:
  - "/CLAUDE.md"
  - ".claude/**/*"
---
# Changing the Claude Code setup

The setup is layers of context and control around the code, not one large
instruction file.

## Principles

- Every line must change behaviour. If Claude would get it right untold, or
  can read it from the code, leave it out.
- Knowledge lives once. A fact sits in one file or script, and every other
  consumer carries a pointer to it.
- Prefer a script to prose: tell an agent to run one command, not to follow
  a description of one.
- Markdown is advisory. Anything that must always happen is a hook.
- Design and implementation stay in lead sessions (`CLAUDE.md`). A subagent
  exists only for context isolation, restricted tools or an independent
  view. Keep them few, narrowly scoped, with precise descriptions so they
  trigger only when needed.
- Choose each subagent's model for its role: the strongest for review,
  cheaper ones for tests. The agent that reads a plan cold runs on the model
  implementation usually uses, so that it trips where the implementer
  would. Lead sessions' models are chosen for each unit (`CLAUDE.md`).
- Each agent definition names the files it must read first.

## How it is built

- `CLAUDE.md` points to other files by plain path, not `@` imports: an
  import loads in full in every session, so it saves no context.
- Rules that apply only during the rewrite are in `.claude/rules/rewrite.md`,
  so that deleting one file removes them.

## Facts checked against the Claude Code documentation

Checked on 2026-12-03 with version 2.1.335, and the second on 2026-12-10.
Check again before relying on them.

- Custom subagents load `CLAUDE.md` and the rules files. The built-in
  Explore and Plan agents do not.
- A rules file with `paths` loads when a matching file is read, written or
  edited. Without it, the file loads in every session. Patterns are relative
  to the project root; a leading `/` anchors one there.
- A subagent's `tools` field takes bare tool names. Limiting Bash to
  certain commands needs a `PreToolUse` hook in the agent's definition.
- A new agent file became usable within the same session, but not at once:
  the first attempt to call it, moments after it was written, failed.
