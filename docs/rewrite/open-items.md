# Nommie rewrite — open items

**Status:** the list of everything not yet decided, each item waiting for a later point in the build. O-32 is what remains of one now mostly decided. O-33 and O-37 are smaller points that a decision left to be settled or confirmed during the build. Last updated 2026-12-18.

When an item is decided, record the outcome in `decisions.md`, remove the decision's pointer to the item, and delete the item here. A decision that leaves a point unsettled adds an item here and cites it. When the list is empty, delete this file; `decisions.md` is then the complete record.

**Sources** are cited as: `D-nn` = `decisions.md`. Background on v2's AI players is in `v2-reference/v2-behaviour-ai.md`.

---

### O-32 — Replacing Caddy or Postgres [Operations]
**Question:** May replacing Caddy or Postgres interrupt every connection? A frontend change does not replace Caddy (D-47); a new Caddy image or a Postgres upgrade does.
**When:** at step 11 of the build order (D-51), with stage two working on public staging.

### O-33 — The memory behind medium and weak difficulty [Product]
**Question:** What memory settings define the medium and weak levels?
**Background:** Strong has perfect memory of the cards played; medium and weak degrade it (D-01). The settings are found by measurement in the simulator, so that the three levels produce clearly different results (D-31).
**When:** at step 8 of the build order (D-51), once a card-counting player and the simulator exist.

### O-37 — Whether `sqlc` can check the removal rule [Operations]
**Question:** Can `sqlc` compile the queries from one commit against the schema from another?
**Background:** The CI check that a migration removes nothing the deployed version's queries still use is designed on that assumption (D-47). If `sqlc` cannot do it, the check needs another means.
**When:** at step 11 of the build order (D-51), when the check is built.
