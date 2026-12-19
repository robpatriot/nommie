# Nommie rewrite — open items

**Status:** the list of everything not yet decided, each item waiting for a later point in the build. O-32 is what remains of one now mostly decided. Last updated 2026-12-18.

When an item is decided, record the outcome in `decisions.md`, remove the decision's pointer to the item, and delete the item here. A decision that leaves a point unsettled adds an item here and cites it. When the list is empty, delete this file; `decisions.md` is then the complete record.

**Sources** are cited as: `D-nn` = `decisions.md`. Background on v2's AI players is in `v2-reference/v2-behaviour-ai.md`.

---

### O-32 — Replacing Caddy or Postgres [Operations]
**Question:** May replacing Caddy or Postgres interrupt every connection? A frontend change does not replace Caddy (D-47); a new Caddy image or a Postgres upgrade does.
**When:** at step 11 of the build order (D-51), with stage two working on public staging.

