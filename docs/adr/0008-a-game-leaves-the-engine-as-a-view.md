# 8. A game leaves the engine only as a view

Status: accepted, on 2026-12-13

## Context
Each player's hand is hidden from the others, and a spectator sees no
hand at all. The version this one replaced had no test that hands stay
hidden, and its page worked out the allowed bids and the follow-suit rule
for itself, in a second language.

## Decision
`engine.ViewFor` is the only way to produce what is sent to a page or
given to an AI player. Nothing outside the engine builds a view from a
state.

- The view is a type of its own, separate from the state. It holds the
  viewer's own hand and nobody else's.
- When it is the viewer's turn, the view holds their legal actions: the
  bids allowed, or the cards that may be played, and for a bid that is
  forbidden the reason.
- A property test checks, for generated states and every seat, that the
  view holds no card of another seat's hand, and that a spectator's view
  holds no hand.

## Alternatives rejected
- **Building what a viewer sees outside the engine,** by leaving parts
  out of the state. Every place that did so would have to get it right,
  and what a viewer may see is a rule.
- **The page working out what is legal.** A second copy of the bidding
  and follow-suit rules, in another language, which can disagree with
  the server.

## Consequences
- One function decides what is hidden, and one test covers it.
- The page holds no rule. It shows the legal actions it is sent.
- An AI player is given what a human in its seat would see, so it cannot
  play from cards it should not know.
- Whatever a page or an AI player needs must be added to the view.
