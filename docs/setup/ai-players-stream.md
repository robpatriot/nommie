# The AI players stream: brief, state and what is left

The working file of the stream that builds the AI players. D-30 and D-31
in `docs/rewrite/decisions.md` are the authority on the design.

## Where it stands

Paused after Reckoner 2.0, which samples its card play. The work is not
part of the port. `docs/future-ideas-ai.md` holds the players' state, how
a change is judged, what next and every idea; a session that takes the
work up again reads it with this file.

The decisions below, with D-30 and D-31, are still to be sorted into
records (`decisions-to-adr.md`) before `docs/setup/` and `docs/rewrite/`
are deleted. O-33, the memory behind the medium and weak levels, is not
decided; `future-ideas-ai.md` carries it. Whether it is closed as deferred
is to be asked before `docs/rewrite/` goes.

## The brief

- **Goal:** one strong AI player, good enough to give a good human player a
  real contest. Beside it, any other AI players, with no limit on their
  number, how they play or how strong they are.
- `docs/game-rules.md` is the authority on the rules.
- The v2 players are not a foundation for Reckoner.
  `docs/rewrite/v2-reference/v2-behaviour-ai.md` describes how they play,
  and is read for ideas worth keeping and mistakes to avoid.
- How the players plug into the server is out of scope. The simulator is a
  separate stream; where an idea needs something from it, state the need.

## What was agreed, and why

1. **A strong player with perfect memory comes first.** The medium and weak
   levels (O-33) wait for it.
2. **No AI player ever targets an individual opponent.** While its own bid
   can be made, a player counts only its own score.
3. **A decision takes about 50 ms at most on one core**, and works to a
   fixed amount of counted work, never a time limit: a time limit would
   stop a game replaying identically (ADR 0054).
4. **Bidding: the two cases are never merged into one estimate of tricks.**
   A bid is scored as the bid that wins the choice of trump and as a bid
   under someone else's trump. It takes the first score when no earlier bid
   equals or exceeds it, and the second otherwise.
5. **Switches are kept light.** A piece of reasoning gets a switch only
   while its worth is in doubt, and the switch is deleted once it is
   measured. The simulator compares any two configurations and knows
   nothing of switches. No switch is in doubt at present; `SampleDeals=0`
   turns sampling off, to keep 1.0's play to hand.
6. **No stored trace of a player's reasoning.** Games replay identically,
   so a decision can be re-run. Each decision scores every legal choice
   before choosing, so those scores can be read on a recorded position.
7. **Reckoner samples its card play, as version 2.0.** Dealing out the
   unseen cards at random and playing each deal through is the usual
   method in strong programs for bridge, skat and spades. Here it is only
   as good as the player used inside the playing-through, it must guess
   how opponents chase their bids, and it never values a play made to find
   something out. Even so it gains about 17 points. It is not a new personality, since a name never names a
   technique (ADR 0037); the major version marks the change. With sampling
   off, Reckoner plays byte for byte as 1.0 does, and that play may later
   be offered as Reckoner's medium level.
8. **Adjusting risk to the standings comes last.** Over 26 rounds, the
   best expected score is close to the best chance of winning until the
   final rounds.
9. **A name never says how a player plays.** A name may say that a player
   thinks; it never says what the player will bid or play, and never names
   the technique behind it: a label such as "bold" gives opponents free
   information. Heuristic keeps v2's name, since it says that it plays by
   rules of thumb but not which. The name a seat shows at the table is a
   separate name.
10. **A version is major or minor by asking.** The design session of every
    unit that changes how a player plays asks which it is and records the
    answer in the plan. A rule is written here once the answers show a
    pattern. No test checks that the version was raised. ADR 0038 holds
    where the version lives.
11. **A ported player is faithful to v2, weaknesses included**, so that it
    is a different opponent and the port can be proved. An improvement is a
    later unit, measured and with a raised version.
12. **Every session of this stream, design and implementation alike, runs
    on Opus.**
