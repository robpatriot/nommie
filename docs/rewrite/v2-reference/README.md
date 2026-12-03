# v2 reference

These files describe the Rust version of Nommie, `nommie-v2`, kept in a separate repository checked out beside this one: what it does, what its tests assert, what was found wrong with it and what its history shows.

- **They are descriptions, not instructions.** What to build is recorded in `../decisions.md`. Where a file here differs from a decision, the decision wins.
- They were produced by reading v2's source. Nothing was built or run. Each file states its own method and confidence.
- They are frozen. Do not update them as the rewrite progresses.

| File | Contents |
|---|---|
| `v2-audit.md` | v2's stack and architecture, and the problems found (`F-nn`) |
| `v2-behaviour-lobby.md` | Creating, joining, leaving, rejoining, spectating and deleting games |
| `v2-behaviour-ui.md` | The game room interface, including a numbered list of accidental behaviours (§14) |
| `v2-behaviour-ai.md` | The AI players, their memory model and the simulator |
| `v2-test-scenarios.md` | Every behaviour v2's tests assert, as a checklist to port from |
| `v2-history-lessons.md` | Lessons from v2's commit history |

Delete this folder, together with `../decisions.md`, once the rewrite has fully superseded v2.
