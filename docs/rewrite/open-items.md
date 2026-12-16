# Nommie rewrite — open items

**Status:** the list of everything not yet decided. Four items remain; each is waiting for a later point in the build. O-31 and O-32 are what remains of two now mostly decided. O-33 and O-37 are smaller points that a decision left to be settled or confirmed during the build. Last updated 2026-12-16.

When an item is decided, record the outcome in `decisions.md`, remove the decision's pointer to the item, and delete the item here. A decision that leaves a point unsettled adds an item here and cites it. When the list is empty, delete this file; `decisions.md` is then the complete record.

**Sources** are cited as: `D-nn` = `decisions.md`. Background on v2's AI players is in `v2-reference/v2-behaviour-ai.md`.

---

### O-31 — What the "check now" listener is [Operations]
**Question:** In stage two of deployment (D-47), what on the host receives the "check now" call and runs the deploy?
**Background:** D-47 fixes the rest: CI publishes the images, a release moves the registry's `production` tag, the release job calls the host and then watches the version endpoint, and the deployer compares `production` with what runs. The host is under this project's control, so what is installed on it is the project's to choose.
**Candidates:**
- A small service in this project's stack. Nothing is installed outside Docker, and it is visible and removable with the rest. It needs Docker's control socket, perhaps through a socket proxy that limits what it can do, and an image of its own, and it must not restart itself during a deploy.
- A service of the host outside Docker, such as a systemd unit that runs the script in `deploy/`. It keeps logs and prevents overlapping runs without extra work.
**Whatever is chosen** stays optional: deploying by hand over SSH still works without it. It must also offer a way to start the same "check now" from the host, without the external call: a command run on the host that reaches the listener wherever it runs (inside its container, if it has one).
**When:** at step 10 of the build order (D-51), with stage one working on public staging.

### O-32 — Two backends, and replacing Caddy or Postgres [Operations]
**Question:** In stage three of deployment (D-47):
1. Do two backend instances run all the time, or does the second exist only during a deploy?
2. May replacing Caddy or Postgres interrupt every connection? A frontend change no longer replaces Caddy (D-47); a new Caddy image or a Postgres upgrade still does.
**Background:** D-47 fixes the outcome and the means: the new backend is ready before the old one stops, the old one shuts down gracefully, and Swarm's rolling update performs the switch. The Swarm spike bore it out, and found one backend updated start-first as good as two during a deploy: the new task is ready before the old one stops, so its streams moved within about 20 ms and no call failed (`docs/setup/deployment-stream.md`).
**When:** at step 11 of the build order (D-51), with stage two working on public staging.

### O-33 — The memory behind medium and weak difficulty [Product]
**Question:** What memory settings define the medium and weak levels?
**Background:** Strong has perfect memory of the cards played; medium and weak degrade it (D-01). The settings are found by measurement in the simulator, so that the three levels produce clearly different results (D-31).
**When:** at step 8 of the build order (D-51), once a card-counting player and the simulator exist.

### O-37 — Whether `sqlc` can check the removal rule [Operations]
**Question:** Can `sqlc` compile the queries from one commit against the schema from another?
**Background:** The CI check that a migration removes nothing the deployed version's queries still use is designed on that assumption (D-47). If `sqlc` cannot do it, the check needs another means.
**When:** at step 11 of the build order (D-51), when the check is built.
