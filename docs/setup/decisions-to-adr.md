# Sorting decisions into records

The lasting decisions of each finished area move from
`docs/rewrite/decisions.md` to `docs/adr/`, one area to a pull request, each
a documents-only unit.

## Where it stands

Done: the engine and storage, the API, connections and sign-in, the
architecture less D-06, the process, testing, and the lifecycle and the
lobby, as records 5 to 35 and `docs/table-rules.md`.

D-06 is untouched: Caddy is not yet in the repository, and a record
describes what was built, so it moves with the deployment decisions.

Next, each when its area is finished: the AI players (D-30 to D-32), the
front end (D-33 to D-37), deployment (D-06, D-47 to D-51), and the scope
and goals (D-01, D-02 and the opening). Ask which is finished before
starting one.

## The pattern

- Sort every paragraph of a decision as the opening of `decisions.md` says,
  then delete the decision, heading and all, and leave no note of where it
  went. Keep under its heading only what is not yet built.
- Remove every citation of a deleted decision, in `docs/rewrite/` and
  `docs/setup/`.
- A record is for a choice that is costly to reverse, has a reason or a
  rejected alternative that was written down, and is not already plain from
  the code: one for each such choice, about forty lines, holding the choice
  and not a description of how it works.
- Write nothing to a topic document that the code, its comments or its
  configuration already say.
- Show the sorting in the summary for review.
