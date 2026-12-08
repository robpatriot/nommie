// The small offsets that keep a trick's cards from lining up exactly.
// `docs/table-layout.md` is the specification.

import { METRICS, type Position } from "./layout";

/**
 * How far each position's card is moved, as a fraction of the card's width.
 * The top and bottom cards move sideways, the left and right cards up or
 * down.
 */
export type TrickJitter = Readonly<Record<Position, number>>;

/** An offset is a whole number of steps, from 1 to this many, either way. */
export const JITTER_LEVELS = 5;

/** A small generator of 32-bit numbers (mulberry32). */
function generator(seed: number): () => number {
  let state = seed | 0;
  return () => {
    state = (state + 0x6d2b79f5) | 0;
    let t = Math.imul(state ^ (state >>> 15), 1 | state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return (t ^ (t >>> 14)) >>> 0;
  };
}

/**
 * The offsets of one trick. The same round and trick always give the same
 * offsets, so a trick's cards never move while it is shown, and it looks the
 * same wherever it is shown.
 */
export function trickJitter(round: number, trick: number): TrickJitter {
  const next = generator(Math.imul(round, 0x9e3779b1) ^ trick);
  const offset = (): number => {
    const sign = next() % 2 === 0 ? -1 : 1;
    const level = (next() % JITTER_LEVELS) + 1;
    return (sign * level * METRICS.trickJitter) / JITTER_LEVELS;
  };
  const top = offset();
  const bottom = offset();
  const left = offset();
  const right = offset();
  // Cards facing each other with the same offset would line their edges up,
  // which is what the offsets are there to prevent.
  return {
    top,
    bottom: bottom === top ? -bottom : bottom,
    left,
    right: right === left ? -right : right,
  };
}
