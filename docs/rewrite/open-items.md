# Nommie rewrite — open items

**Status:** the list of everything not yet decided. One item remains; it is waiting for a later point in the build. Last updated 2026-12-05.

When an item is decided, record the outcome in `decisions.md` and delete the item here. When the list is empty, delete this file; `decisions.md` is then the complete record.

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
