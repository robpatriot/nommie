# Nommie rewrite — open items

**Status:** the list of everything not yet decided, each item waiting for a later point in the build. O-31 and O-32 are what remains of two now mostly decided. O-33 and O-37 are smaller points that a decision left to be settled or confirmed during the build. O-41 to O-44 came out of the change to images built by CI. Last updated 2026-12-17.

When an item is decided, record the outcome in `decisions.md`, remove the decision's pointer to the item, and delete the item here. A decision that leaves a point unsettled adds an item here and cites it. When the list is empty, delete this file; `decisions.md` is then the complete record.

**Sources** are cited as: `D-nn` = `decisions.md`. Background on v2's AI players is in `v2-reference/v2-behaviour-ai.md`.

---

### O-31 — How GitHub's call reaches the deployer [Operations]
**Question:** In stage two of deployment (D-47), what receives the call from GitHub, and how does it start a deploy?
**Background:** D-47 fixes the rest. The deployer is a container, started by hand, then polling, then called. The call is its last part and is for hosts that accept one. It carries no instruction: the deployer learns what to deploy from the registry. A service of the host outside Docker, such as a systemd unit, is ruled out: nothing is installed on a host that may be an external party's.
**To settle:**
- Whether the call arrives through Caddy on a path of its own, with a rate limit, or another way.
- Whether it is signed.
- Whether what listens is kept apart from what holds Docker's control socket, which amounts to control of the host, and whether a proxy limits what that socket allows.
**When:** at the last part of step 10 of the build order (D-51), with polling working on public staging. Whether the socket needs a proxy is asked earlier, at the first part, which already uses it.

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

### O-41 — Whether a published image replaces the release gate [Operations]
**Question:** Does "the commit's images are in the registry" replace asking GitHub's API whether CI passed (`deploy/ci-verdict` and `--ci-unreachable`)?
**Background:** CI publishes only after every test has passed (D-47), so a published image already says what the gate asks. Keeping both is a second check of one fact, which can disagree with the first.
**Suggested:** replace it.
**When:** when publishing and pulling are built, in step 9 of the build order (D-51).

### O-42 — Whether a deploy pins images by digest [Operations]
**Question:** Does a deploy of published images pass `--resolve-image always`, so that each service names the exact image and not only its tag?
**Background:** A digest cannot come to mean another image. But Swarm replaces a service whenever its image's name changes, digest included. If `postgres:18.7` is published again upstream, an ordinary deploy would restart Postgres; and if the registry cannot be reached, the name loses its digest, which could restart Postgres and Caddy together. Tags that are written once (D-47) already give most of the benefit for this project's own images.
**Suggested:** pin this project's images, and Postgres and Caddy only if those restarts are prevented.
**When:** with O-41.

### O-43 — Where an environment's values live [Operations]
**Question:** Where is the one authoritative copy of a public environment's file of values, such as `production.env`?
**Background:** Every way of deploying needs it: the deployer on the host, and a deploy from the development machine (D-47). It holds the site's name and personal emails, so it is in neither the repository nor an image, and a host is given no checkout to keep it in.
**Candidates:** a file on the host, mounted into the deployer, which a deploy from the development machine must fetch; or an object in the swarm, which every way of deploying can reach, though a Swarm secret can be read only from inside a service.
**When:** at the first part of step 10 of the build order (D-51).

### O-44 — How a failed automatic deploy reaches a person [Operations]
**Question:** When the deployer fails, or holds, how does anyone find out?
**Background:** With polling, nothing that a person watches started the deploy. The first design had the release job watch the site's public version endpoint and fail when the new commit did not appear. That still works with polling, with a wait longer than the polling interval, but needs the site's name as a secret in GitHub, and fails falsely while public staging's machine is asleep or a hold is on.
**When:** when polling is built, in step 10 of the build order (D-51).
