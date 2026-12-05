# Nommie rewrite — open items

**Status:** the list of everything not yet decided. Ten items remain; each is waiting for a later point in the build. O-30 to O-32 are questions with options to weigh. O-33 to O-39 are smaller points that a decision left to be settled or confirmed during the build. Last updated 2026-12-05.

When an item is decided, record the outcome in `decisions.md`, remove the decision's pointer to the item, and delete the item here. A decision that leaves a point unsettled adds an item here and cites it. When the list is empty, delete this file; `decisions.md` is then the complete record.

**Sources** are cited as: `D-nn` = `decisions.md`. Background on v2's AI players is in `v2-reference/v2-behaviour-ai.md`.

---

### O-30 — Which three personalities [Product]
**Question:** What should distinguish the three AI personalities?
**Background:** In v2, bidding differs across the three serious AI players, but card play differs clearly only between Tactician and the other two, which is why differences are not obvious. Details are in `v2-reference/v2-behaviour-ai.md`.
**Constraints agreed so far:**
- **No personality targets an individual player.** A "spoiler" that sets out to break one opponent's bid was considered and rejected, because a player could feel singled out.
- **A personality must not hand opponents reliable inside information.** Labels such as "cautious" or "bold" tell human players how that AI will bid. Giving the AI a character name does not hide it, because the host chose the personality and knows which is which.
- The differences need more thought before deciding.
**Directions to consider:**
1. Differ in playing style, not bidding bias: how they lead, when they draw trumps, how they discard. Visible on the table, and less directly exploitable than a known bidding tendency.
2. Make a personality a tendency, not a rule: each mixes its behaviour with some randomness, so it has a recognisable character but cannot be relied on.
3. Persistent named characters whose personality is not stated: players learn what a character is like by playing against it, as they would a person. This conflicts with the host knowingly choosing a personality (D-01) unless the host picks a character, not a description.
4. Ask whether a "temperament" is a deviation from best play. If so, personalities trade strength for flavour, and at strong difficulty they should converge.
**Also decide here:** how AI seats are named. v2 picks a random name from a pool of 16. If personalities become named characters, the name is the personality; otherwise use a name pool that avoids names already at the table.
**When:** at step 8 of the build order (D-51), once the simulator can show how candidates actually play and the interface lets a person play against them.

### O-31 — How a merged change reaches the host [Operations]
**Question:** In stage two of deployment (D-47), what carries a change from the main branch to production?
**Background:** In stage one the host builds the images itself, from a script run by hand. The host is on a home connection with a changing address (D-06).
**Directions to consider:**
1. CI builds the images and pushes them to a registry; the host notices a new image and pulls it. The host needs a registry credential and makes only outbound connections.
2. CI connects to the host and runs the deploy script. CI then holds a credential that can change production, and the host must accept inbound connections from CI.
3. A CI runner on the host itself runs the deploy script. Nothing is published and no inbound connection is needed, but the host runs whatever the workflow says.
**Also decide here:** where the images are built from then on, and how a failed deploy is reported.
**When:** at step 10 of the build order (D-51), with stage one working in production.

### O-32 — How a rolling update works on one host [Operations]
**Question:** In stage three of deployment (D-47), what performs the switch from the old backend to the new one?
**Background:** D-47 fixes the outcome: the new backend is ready before the old one stops, and the old one shuts down gracefully (D-21). It does not fix the means. Everything runs on one host under Compose, which has no rolling update of its own.
**Decide:**
1. The mechanism: a deploy script that starts, checks and stops containers in order, or an orchestrator that does it.
2. Whether two backend instances run all the time or the second exists only during a deploy.
3. How Caddy learns which instances may receive calls.
4. Whether to accept that replacing Caddy or Postgres interrupts every connection. A frontend change no longer replaces Caddy (D-47); a new Caddy image or a Postgres upgrade still does.
**When:** at step 11 of the build order (D-51), with stage two working in production.

### O-33 — The memory behind medium and weak difficulty [Product]
**Question:** What memory settings define the medium and weak levels?
**Background:** Strong has perfect memory of the cards played; medium and weak degrade it (D-01). The settings are found by measurement in the simulator, so that the three levels produce clearly different results (D-31).
**When:** at step 8 of the build order (D-51), once a card-counting player and the simulator exist.

### O-34 — Which of four doubtful error codes survive [API]
**Question:** Are `INVALID_ID_TOKEN`, `SEAT_TAKEN`, `NOT_A_MEMBER` and `AI_PROFILE_NOT_FOUND` removed from the starting inventory?
**Background:** Later decisions took away the case for each (D-20 gives the reasons). Remove a code unless a real case for it remains.
**When:** at step 6 of the build order (D-51), when the codes are defined in protobuf.

### O-35 — How Caddy runs in development [Process]
**Question:** Does Caddy run in Docker or on the host in development, and how does it reach the backends?
**Background:** In development Postgres runs in Docker, and the backends and the frontend dev server run on the host (D-44). The spike ran Caddy and the backend together in Docker, which does not answer how Caddy reaches backends on the host. Until this is decided the Vite dev server proxies `/api` to Go (D-10).
**When:** at step 6 of the build order (D-51), with `just dev`.

### O-36 — Whether TanStack Router and Query are still the right choice [Frontend]
**Question:** Do the two libraries chosen in D-34 still fit when frontend work starts?
**Background:** D-34 chose them some time before the frontend is built and asks for their current state to be confirmed first. If either no longer fits, D-34 changes.
**When:** at the start of step 7 of the build order (D-51).

### O-37 — Whether `sqlc` can check the removal rule [Operations]
**Question:** Can `sqlc` compile the queries from one commit against the schema from another?
**Background:** The CI check that a migration removes nothing the main branch's queries still use is designed on that assumption (D-47). If `sqlc` cannot do it, the check needs another means.
**When:** at step 11 of the build order (D-51), when the check is built.

### O-38 — How the finished-games list gets its final scores [Storage]
**Question:** Are a finished game's final scores summed from its round scores when the list is read, or stored on the game when it finishes?
**Background:** The lobby lists each player's five most recent finished games with their final scores, and a history page lists all of them (D-26). Stored round scores are per round (D-15). Summing 104 rows for each game listed may be fine. D-15 allows storing a finished game's result, written from the engine's result, if it is not.
**When:** at step 6 of the build order (D-51), with the query for the list.

### O-39 — What an AI seat is called before the personalities exist [Product]
**Question:** What name does an AI seat show from step 7, when the frontend is built, until O-30 decides how AI seats are named?
**Background:** The engine's AI seat holds a personality and a difficulty and no name, and nothing stores one (D-15). An AI's name must never match a seated human's (D-27). O-30 settles naming for good at step 8, after the frontend needs something to show. If a name is chosen for each seat and not derived, the seat's row needs a column for it.
**When:** at step 7 of the build order (D-51), with the game room.
