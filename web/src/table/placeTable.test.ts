import { describe, expect, it } from "vitest";
import { layoutTable, METRICS } from "./layout";
import {
  placeTable,
  SIDE_COLUMN_SHARE,
  SIDE_COLUMN_WIDTH,
} from "./useTableLayout";

const HAND = { top: 13, bottom: 0 };

describe("placeTable", () => {
  it("puts the side column beside a table that keeps its largest cards", () => {
    const placed = placeTable({ width: 1280, height: 660 }, HAND);
    expect(placed.side).toBe("beside");
    expect(placed.layout.cardWidth).toBe(METRICS.cardWidthMax);
    expect(placed.layout.size.width).toBeLessThanOrEqual(
      1280 - SIDE_COLUMN_WIDTH,
    );
  });

  it("puts it beside a table whose cards keep SIDE_COLUMN_SHARE of their size", () => {
    // The cross fits at the largest cards in the whole width; beside the
    // column, with its pills in a strip, at a little less.
    const space = { width: 820, height: 1000 };
    const full = layoutTable({ ...space, hand: HAND });
    const placed = placeTable(space, HAND);
    expect(placed.side).toBe("beside");
    expect(placed.layout.table).toBe("cross");
    expect(placed.layout.cardWidth).toBeLessThan(full.cardWidth);
    expect(placed.layout.cardWidth).toBeGreaterThanOrEqual(
      SIDE_COLUMN_SHARE * full.cardWidth,
    );
  });

  it("puts it below where beside it would make the cards much smaller", () => {
    const space = { width: 400, height: 500 };
    const placed = placeTable(space, HAND);
    expect(placed.side).toBe("below");
    expect(placed.layout).toEqual(layoutTable({ ...space, hand: HAND }));
    expect(
      layoutTable({
        width: space.width - SIDE_COLUMN_WIDTH,
        height: space.height,
        hand: HAND,
      }).cardWidth,
    ).toBeLessThan(SIDE_COLUMN_SHARE * placed.layout.cardWidth);
  });

  it("puts it below where beside it the cross of seats would become the stacked table", () => {
    // Room for the cross at the largest cards in the whole width; beside
    // the column, only the stacked table keeps them that large.
    const space = { width: 780, height: 1000 };
    const narrowed = layoutTable({
      width: space.width - SIDE_COLUMN_WIDTH,
      height: space.height,
      hand: HAND,
    });
    expect(narrowed.table).toBe("stacked");
    expect(narrowed.cardWidth).toBe(METRICS.cardWidthMax);

    const placed = placeTable(space, HAND);
    expect(placed.side).toBe("below");
    expect(placed.layout.table).toBe("cross");
    expect(placed.layout.cardWidth).toBe(METRICS.cardWidthMax);
  });

  it("puts it below where beside it the table would not fit", () => {
    expect(placeTable({ width: 300, height: 300 }, HAND).side).toBe("below");
  });
});
