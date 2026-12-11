import type { Move } from "../live/pendingMove";
import { sameCard } from "./cards";
import type { TableModel } from "./tableModel";

/**
 * The table with the viewer's pending move laid over it: their bid on their
 * seat, their trump named, or their card out of the hand and in the trick.
 * It shows the move alone and nothing that follows from it: whose turn is
 * next, who wins the trick and what phase comes are the server's to say. No
 * rule of the game is here. Nothing is laid over a table the viewer has no
 * seat at.
 */
export function withPending(model: TableModel, move: Move | null): TableModel {
  const viewer = model.viewer;
  if (!move || !viewer) return model;

  switch (move.kind) {
    case "bid": {
      const bidding = { ...viewer, bid: move.tricks };
      return {
        ...model,
        seats: model.seats.map((seat) => (seat === viewer ? bidding : seat)),
        toAct: model.toAct === viewer ? bidding : model.toAct,
        viewer: bidding,
        bidsMade: model.bidsMade + move.tricks,
      };
    }
    case "trump":
      return { ...model, trump: move.trump };
    case "card":
      return {
        ...model,
        hand: model.hand?.filter((card) => !sameCard(card, move.card)) ?? null,
        // The choice is made: no card of the hand is being chosen from.
        playable: null,
        trick: {
          ...model.trick,
          plays: [
            ...model.trick.plays,
            {
              seat: viewer.seat,
              position: viewer.position,
              card: move.card,
              winning: false,
            },
          ],
        },
      };
  }
}
