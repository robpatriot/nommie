# Handover: continuing the AI setup work in Claude Code

I have been working out best practice for setting up Claude on a software project, in a separate chat. From here I want to continue that work with you directly in the project, so you can see the code and create the files.

## What exists

- stage-1-claude-setup-brief.md is the brief produced from that discussion. It is the authoritative record of what we decided for stage 1, including the reasoning behind the design principles. Read it in full before doing anything else.
- A unified rewrite decisions file describes what the rewrite changes (including Rust to Go). I will give you its path. It is the source of truth for the project itself. The setup brief covers how we work, not what we build.

## Context in brief

The project is an existing, working web application with a front end and a back end, written in Rust and now being rewritten in Go. The old code stays as a reference for behaviour only. I want the working setup built before any rewrite code is written, so the rewrite happens under the agreed rules. Some pieces depend on code existing, so the setup is being built in stages.

## What I want from you now

1. Read the stage 1 brief and the rewrite decisions file.
2. Follow the way of working in the brief: plan first, wait for my approval, ask rather than assume, check current Claude Code documentation for file formats and hook details, and write no application code in stage 1.
3. Tell me where you disagree with the brief or where current Claude Code behaves differently. I want independent views, not agreement.
4. Begin with stage 1.

## Agreed stages

Stage 1, now: the foundation. Lean CLAUDE.md skeleton, folder structure, conventions file, testing doc and test script stub, reviewer subagent definition, cheap per edit hooks. Details are in the brief.

Later stages, to be briefed one at a time as I reach them. This is the current candidate order, and I may change it:

- Permissions and sandboxing. An allowlist for routine commands and a denylist for destructive ones. This will show up first, as approval prompts, so it may be settled early and incrementally.
- Wiring the test script to real tests once the first Go code exists, plus the Stop hook quality gate (runs when a turn finishes, only when relevant files changed, scoped by area, with a loop limit).
- The test engineer subagent. It works from the spec and public interfaces rather than the implementation, and reports failures without fixing code.
- The adversarial loop rules. When the reviewer and test engineer are called, what each receives, a cap of one or two rounds, and who decides when to stop.
- Git workflow. A clear unit of work per task, usually a branch or commit boundary, so the reviewer has something concrete to examine.
- Cost tuning based on real usage: model per role, context size, when to start fresh sessions, spotting runaway loops.
- The architecture section of CLAUDE.md and the gotchas list, both grown from real work.
- Later and only if a real need appears: MCP connections, skills for repeated procedures, an explorer subagent, a security or dependency auditor, and a way of testing the setup itself.

## Principles to keep in mind throughout

- Planning, design and implementation stay in the main session. Subagents are for independence, restricted tools or context isolation, not for role play.
- Knowledge lives once. Everything else points to it.
- Prefer scripts and hooks over prose when behaviour must be reliable.
- Keep every file lean, and keep tool output terse.
- The setup grows from real friction. Do not add speculative content.
