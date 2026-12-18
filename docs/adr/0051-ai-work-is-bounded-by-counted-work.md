# 51. An AI decision's work is bounded by counting it, never by a clock

Status: accepted, on 2026-12-18

## Context
Reckoner chooses each card by sampling: it deals the unseen cards at random
many times and plays the round out on each deal. More deals play better and
cost more, and a decision should take about 50 ms at most on one core. The
cost of one deal varies widely: on the first trick of a 13-card round it is
many times that of a late trick. A game must replay identically from its
seed and seating, on any machine and under any load, since replay is how
games are checked and decisions examined.

## Decision
- A sampled decision stops on counted work. The work counted is the play
  of the seats in the deals played out: each time a seat chooses among two
  or more cards, the number of cards it chooses among times the number of
  cards in its hand. A choice of one card counts nothing.
- Deals are played one at a time. Before each deal after the first, the
  decision stops if the work so far has reached the budget
  (`Settings.SampleWork`); it also stops at a cap on the number of deals
  (`Settings.SampleDeals`). At least one deal is always played.
- The budget bounds the longest decision; the cap bounds the mean, which
  is the cost on the server, in the tests and in every simulator run.
- No AI player reads the time to decide anything.

## Alternatives rejected
- **A time limit.** A game would no longer replay identically, and a
  decision would depend on the machine and its load.
- **A fixed number of deals.** 30 deals took 145 ms on the first trick of
  the 13-card rounds, three times the limit; the budget cost almost nothing
  in score.
- **A number of deals set by hand size.** A table of numbers to tune, and a
  decision's cost depends on the cards still to play and the choices open
  as well as on the hand size.

## Consequences
- A decision is repeatable everywhere, and the same budget holds the
  longest decision near its limit at every hand size.
- The budget is tied to how long the valuation takes per unit counted. A
  change that makes the valuation slower or faster, or a slower machine,
  moves the longest decision, and the budget is measured again.
- A new technique that searches, such as sampled bidding, counts its work
  the same way rather than timing itself.
