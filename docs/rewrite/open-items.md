# Nommie rewrite — open items

**Status:** the list of everything not yet decided. Seven items remain; each is waiting for a later point in the build. O-30 and O-32 are questions with options to weigh. O-31 is what remains of one now mostly decided. O-33, O-37, O-38 and O-40 are smaller points that a decision left to be settled or confirmed during the build. Last updated 2026-12-10.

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

### O-31 — What runs the deploy trigger, and how a failure is reported [Operations]
**Question:** In stage two of deployment (D-47), what runs the host's script on its schedule, and how does a failed deploy reach a person?
**Background:** D-47 fixes the rest: CI publishes the images, a version tag moves the registry's `production` tag, and a script in `deploy/` on the host follows that tag and runs the deploy script. The host is a shared machine administered by someone else, so what may be installed on it is not this project's to decide alone.
**Decide:**
1. What runs the script. It does not care what starts it, so this is a few lines either way.
   - The schedule of the account that deploys (a crontab entry or a user-level systemd timer), with a lock so that runs do not overlap. Needs no root and changes nothing system-wide. Preferred if that account can run Docker.
   - A small container in this project's compose project. Nothing is installed outside Docker, and it is visible and removable with the rest. It needs Docker's control socket and an image of its own, and must not restart itself during a deploy.
   - A system-wide systemd timer. Prevents overlap and keeps logs without extra work, but needs root on a machine that is not this project's.
2. How a failure is reported. The monitoring service that receives the backup job's reports (D-48, D-50) is the first candidate.
3. Whether moving `production` back to an earlier commit is a supported way to roll back, given that a rollback publishes the frontend first (D-47), or whether a rollback is always made by hand.
**Before deciding:** find out what access the deploying account has on the host; step 9 establishes it. Tell the host's administrator that deploys will restart containers unattended, and ask which of the first two is preferred. Look again at the existing tools, which change quickly: Doco-CD, which polls and applies a compose project, and the maintained forks of Watchtower, whose original was archived in December 2025. D-47 records why none was chosen; confirm that the reasons still hold.
**A further candidate, raised after D-47:** a small deployer on the host that GitHub calls when a version is tagged. It accepts only requests signed by GitHub's OIDC provider for this repository's release workflow, with tests that the others are refused, and may reach Docker through a socket proxy that limits what it can do. OIDC answers D-47's objection about a credential that can change production: nothing outside holds one. It does not answer the other two: it needs an inbound connection to a home address, and it controls Docker on a shared host. If chosen, it stays optional, and deploying by hand over SSH still works without it.
**When:** at step 10 of the build order (D-51), with stage one working in production.

### O-32 — How a rolling update works on one host [Operations]
**Question:** In stage three of deployment (D-47), what performs the switch from the old backend to the new one?
**Background:** D-47 fixes the outcome: the new backend is ready before the old one stops, and the old one shuts down gracefully (D-21). It does not fix the means. Everything runs on one host under Compose, which has no rolling update of its own.
**Decide:**
1. The mechanism: a deploy script that starts, checks and stops containers in order, or an orchestrator that does it.
2. Whether two backend instances run all the time or the second exists only during a deploy.
3. How Caddy learns which instances may receive calls.
4. Whether to accept that replacing Caddy or Postgres interrupts every connection. A frontend change no longer replaces Caddy (D-47); a new Caddy image or a Postgres upgrade still does.
**A candidate for the mechanism: Docker Swarm on the one host.** It performs rolling updates itself. Adopting it would change several things D-47 assumes of Compose:
- Swarm has no `depends_on`, so the backend must retry its database connection at startup instead of relying on Postgres's health check. Today it pings once and exits.
- Credentials become Swarm secrets, read by the backend through `_FILE` variables; other settings stay plain variables. Autolock would be off, so the host restarts unattended.
- `docker stack deploy` does not merge files as Compose does. The per-environment file is merged with `docker compose config` first, and the result deployed.
- The ingress network hides callers' addresses, which the rate limits key on (D-21). Caddy's port must be published in host mode.
- Ports 2377, 7946 and 4789 must not be reachable from outside the host's network.
- `docker swarm init` changes the Docker daemon for every container on the host, which is administered by someone else. Ask before choosing it.
**When:** at step 11 of the build order (D-51), with stage two working in production.

### O-33 — The memory behind medium and weak difficulty [Product]
**Question:** What memory settings define the medium and weak levels?
**Background:** Strong has perfect memory of the cards played; medium and weak degrade it (D-01). The settings are found by measurement in the simulator, so that the three levels produce clearly different results (D-31).
**When:** at step 8 of the build order (D-51), once a card-counting player and the simulator exist.

### O-37 — Whether `sqlc` can check the removal rule [Operations]
**Question:** Can `sqlc` compile the queries from one commit against the schema from another?
**Background:** The CI check that a migration removes nothing the deployed version's queries still use is designed on that assumption (D-47). If `sqlc` cannot do it, the check needs another means.
**When:** at step 11 of the build order (D-51), when the check is built.

### O-38 — How the finished-games list gets its final scores [Storage]
**Question:** Are a finished game's final scores summed from its round scores when the list is read, or stored when it finishes; and if stored, in two columns on `game_seats` or in a table of their own?
**Background:** The lobby lists each player's five most recent finished games with their final scores, and a history page lists all of them (D-26). Stored round scores are per round (D-15). Summing 104 rows for each game listed may be fine. D-15 allows storing a finished game's result, written from the engine's result, if it is not. Whatever is chosen, the winner comes from the engine, never from a query (D-12). Columns on `game_seats` were once agreed and then reopened before anything was built; the options and their trade-offs are set out in `docs/setup/backend-stream.md`, under finished games.
**When:** at step 6 of the build order (D-51), with the query for the list.

### O-40 — Whether to record when an AI played a seat for a human [Storage]
**Question:** Should the stored game say which bids and cards of a seat were made by the AI standing in for a human who had left?
**Background:** A seat's row holds who is in it now (D-15, D-25). The bids and plays record the seat and not who was playing it, so a game replayed from its rows shows what each seat did and cannot show which moves were the human's. Nothing reads this today: the scoreboard and the history are by seat.
**When:** before go-live, or when the history page (D-26) or anything else needs to tell a human's moves from a stand-in's.
