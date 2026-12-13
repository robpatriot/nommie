# Nommie rewrite — open items

**Status:** the list of everything not yet decided. Six items remain; each is waiting for a later point in the build. O-30 is a question with options to weigh. O-31 and O-32 are what remains of two now mostly decided. O-33, O-37 and O-40 are smaller points that a decision left to be settled or confirmed during the build. Last updated 2026-12-12.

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
**Also decide here:** how AI seats are named. **What is in place is a placeholder, expected to be replaced here:** the page derives a name from the seat number, from four names in its message files, and nothing stores or sends one (D-27). When naming is decided, remove that function and its four messages, and rewrite D-27's rule. If a name is then chosen for each seat and not derived, the seat's row and the API's `AiPlayer` need a field for it. v2 picks a random name from a pool of 16. If personalities become named characters, the name is the personality; otherwise use a name pool that avoids names already at the table.
**When:** at step 8 of the build order (D-51), once the simulator can show how candidates actually play and the interface lets a person play against them.

### O-31 — What the "check now" listener is [Operations]
**Question:** In stage two of deployment (D-47), what on the host receives the "check now" call and runs the deploy?
**Background:** D-47 fixes the rest: CI publishes the images, a release moves the registry's `production` tag, the release job calls the host and then watches the version endpoint, and the deployer compares `production` with what runs. The host is under this project's control, so what is installed on it is the project's to choose.
**Candidates:**
- A small service in this project's stack. Nothing is installed outside Docker, and it is visible and removable with the rest. It needs Docker's control socket, perhaps through a socket proxy that limits what it can do, and an image of its own, and it must not restart itself during a deploy.
- A service of the host outside Docker, such as a systemd unit that runs the script in `deploy/`. It keeps logs and prevents overlapping runs without extra work.
**Whatever is chosen** stays optional: deploying by hand over SSH still works without it.
**When:** at step 10 of the build order (D-51), with stage one working in production.

### O-32 — Two backends, and replacing Caddy or Postgres [Operations]
**Question:** In stage three of deployment (D-47):
1. Do two backend instances run all the time, or does the second exist only during a deploy?
2. May replacing Caddy or Postgres interrupt every connection? A frontend change no longer replaces Caddy (D-47); a new Caddy image or a Postgres upgrade still does.
**Background:** D-47 fixes the outcome and the means: the new backend is ready before the old one stops, the old one shuts down gracefully (D-21), and Swarm's rolling update performs the switch. The Swarm spike bore it out, and found one backend updated start-first as good as two during a deploy: the new task is ready before the old one stops, so its streams moved within about 20 ms and no call failed (`docs/setup/deployment-stream.md`).
**When:** at step 11 of the build order (D-51), with stage two working in production.

### O-33 — The memory behind medium and weak difficulty [Product]
**Question:** What memory settings define the medium and weak levels?
**Background:** Strong has perfect memory of the cards played; medium and weak degrade it (D-01). The settings are found by measurement in the simulator, so that the three levels produce clearly different results (D-31).
**When:** at step 8 of the build order (D-51), once a card-counting player and the simulator exist.

### O-37 — Whether `sqlc` can check the removal rule [Operations]
**Question:** Can `sqlc` compile the queries from one commit against the schema from another?
**Background:** The CI check that a migration removes nothing the deployed version's queries still use is designed on that assumption (D-47). If `sqlc` cannot do it, the check needs another means.
**When:** at step 11 of the build order (D-51), when the check is built.

### O-40 — Whether to record when an AI played a seat for a human [Storage]
**Question:** Should the stored game say which bids and cards of a seat were made by the AI standing in for a human who had left?
**Background:** A seat's row holds who is in it now (D-15, D-25). The bids and plays record the seat and not who was playing it, so a game replayed from its rows shows what each seat did and cannot show which moves were the human's. Nothing reads this today: the scoreboard and the history are by seat.
**When:** before go-live, or when the history page (D-26) or anything else needs to tell a human's moves from a stand-in's.
