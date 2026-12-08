import { describe, expect, test } from "vitest";
import { METRICS, POSITIONS, type Position } from "./layout";
import { JITTER_LEVELS, trickJitter } from "./trickJitter";

const TOLERANCE = 1e-6;
const ROUNDS = Array.from({ length: 40 }, (_, i) => i);
const TRICKS = Array.from({ length: 16 }, (_, i) => i);
const STEP = METRICS.trickJitter / JITTER_LEVELS;

function everyTrick(): { round: number; trick: number }[] {
  return ROUNDS.flatMap((round) => TRICKS.map((trick) => ({ round, trick })));
}

function offsets(round: number, trick: number): Record<Position, number> {
  return trickJitter(round, trick);
}

describe("trickJitter", () => {
  test("gives an offset for each of the four positions", () => {
    for (const { round, trick } of everyTrick()) {
      expect(Object.keys(offsets(round, trick)).sort()).toEqual(
        [...POSITIONS].sort(),
      );
    }
  });

  test("every offset is a whole number of steps, from 1 to JITTER_LEVELS, never 0", () => {
    const bad: string[] = [];
    for (const { round, trick } of everyTrick()) {
      const jitter = offsets(round, trick);
      for (const position of POSITIONS) {
        const steps = jitter[position] / STEP;
        const whole = Math.round(steps);
        if (Math.abs(steps - whole) > TOLERANCE) {
          bad.push(`${String(round)}/${String(trick)} ${position}: not whole`);
        } else if (Math.abs(whole) < 1 || Math.abs(whole) > JITTER_LEVELS) {
          bad.push(
            `${String(round)}/${String(trick)} ${position}: ${String(whole)}`,
          );
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("offsets go either direction, at every level", () => {
    const seen = new Set<number>();
    for (const { round, trick } of everyTrick()) {
      const jitter = offsets(round, trick);
      for (const position of POSITIONS) {
        seen.add(Math.round(jitter[position] / STEP));
      }
    }
    const expected: number[] = [];
    for (let level = 1; level <= JITTER_LEVELS; level++) {
      expected.push(-level, level);
    }
    expect([...seen].sort((a, b) => a - b)).toEqual(
      expected.sort((a, b) => a - b),
    );
  });

  test("the same round and trick always give the same offsets", () => {
    const first = everyTrick().map(({ round, trick }) => offsets(round, trick));
    // Asking for other tricks in between changes nothing.
    offsets(99, 3);
    offsets(0, 0);
    const second = everyTrick().map(({ round, trick }) =>
      offsets(round, trick),
    );
    expect(second).toEqual(first);
  });

  test("top and bottom never get the same offset, nor left and right", () => {
    const bad: string[] = [];
    for (const { round, trick } of everyTrick()) {
      const jitter = offsets(round, trick);
      if (Math.abs(jitter.top - jitter.bottom) < TOLERANCE) {
        bad.push(`${String(round)}/${String(trick)} top = bottom`);
      }
      if (Math.abs(jitter.left - jitter.right) < TOLERANCE) {
        bad.push(`${String(round)}/${String(trick)} left = right`);
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("over the tricks of a round the offsets are not all alike", () => {
    for (const round of ROUNDS) {
      const distinct = new Set(
        TRICKS.map((trick) => JSON.stringify(offsets(round, trick))),
      );
      expect(distinct.size, `round ${String(round)}`).toBeGreaterThan(1);
    }
  });

  test("no offset is further than METRICS.trickJitter", () => {
    for (const { round, trick } of everyTrick()) {
      const jitter = offsets(round, trick);
      for (const position of POSITIONS) {
        expect(Math.abs(jitter[position])).toBeLessThanOrEqual(
          METRICS.trickJitter + TOLERANCE,
        );
      }
    }
  });
});
