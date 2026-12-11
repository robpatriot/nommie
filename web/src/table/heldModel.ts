// The table while a completed trick is held on it, read from the snapshot
// that completed it. Like `tableModel`, it works nothing out that the server
// has not said.

import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Hold } from "../live/display";
import type { SeatName } from "./seatNames";
import {
  completedTrick,
  historyOf,
  progressOf,
  seatViews,
  type TableModel,
} from "./tableModel";

/**
 * The table of a hold: the held trick, with its winner marked, in the round
 * it belongs to. No seat is to act. The one thing read from `latest`, the
 * newest snapshot, is whether the viewer may already play: the next leader
 * may play through the pause, and a viewer who is to act but may not yet
 * play is told the table is pausing.
 */
export function heldModel(
  hold: Hold,
  latest: GameSnapshot,
  names: readonly (SeatName | null)[],
): TableModel | null {
  const from = hold.from;
  const game = progressOf(from);
  if (!game) return null;
  const viewerSeat = from.viewer?.seat ?? Seat.SEAT_UNSPECIFIED;
  const seated = viewerSeat !== Seat.SEAT_UNSPECIFIED;

  if (hold.kind === "trick") {
    if (from.state.case !== "playing") return null;
    const playing = from.state.value;
    const round = playing.round;
    const trick = playing.tricks.at(-1);
    if (!round || !trick) return null;
    const done = playing.tricks.length;
    const seats = seatViews(from, game, names, {
      dealer: round.dealer,
      toAct: null,
      bids: playing.bids,
      won: playing.tricksWon,
      winner: trick.winner,
      results: null,
    });

    const now = latest.state.case === "playing" ? latest.state.value : null;
    const viewerActs = seated && now?.round?.toAct === viewerSeat;
    const playThrough =
      viewerActs &&
      now.round?.number === round.number &&
      now.plays.length === 0;
    const previous = playing.tricks.at(-2);

    return {
      phase: "playing",
      round: round.number,
      handSize: round.handSize,
      trump: playing.trump,
      bidsMade: playing.bids.reduce((sum, bid) => sum + bid, 0),
      seats,
      toAct: null,
      viewer: seats.find((each) => each.viewer) ?? null,
      bidOptions: null,
      trumpChoices: null,
      hand: seated ? round.hand : null,
      playable: playThrough && now.playable.length > 0 ? now.playable : null,
      trick: completedTrick(seats, done, trick),
      held: "trick",
      pausing: viewerActs && !playThrough,
      previousTrick: previous
        ? completedTrick(seats, done - 1, previous)
        : null,
      completed: historyOf(game, seats),
    };
  }

  const result = game.completed.at(-1);
  const trick = game.lastTrick;
  if (!result || !trick) return null;
  const seats = seatViews(from, game, names, {
    dealer: result.dealer,
    toAct: null,
    bids: result.bids,
    won: result.tricks,
    winner: trick.winner,
    results: { made: result.made, points: result.scores },
  });
  const before =
    hold.before.state.case === "playing" ? hold.before.state.value : null;
  const previous = before?.tricks.at(-1);

  return {
    phase: "playing",
    round: game.completed.length,
    handSize: result.handSize,
    trump: result.trump,
    bidsMade: result.bids.reduce((sum, bid) => sum + bid, 0),
    seats,
    toAct: null,
    viewer: seats.find((each) => each.viewer) ?? null,
    bidOptions: null,
    trumpChoices: null,
    // The next round's cards wait for the hold to end.
    hand: seated ? [] : null,
    playable: null,
    trick: completedTrick(seats, result.handSize, trick),
    held: "round",
    pausing: false,
    previousTrick:
      before && previous
        ? completedTrick(seats, before.tricks.length, previous)
        : null,
    completed: historyOf(game, seats),
  };
}
