// @vitest-environment jsdom
import { render } from "@testing-library/react";
import { createTranslator, IntlProvider } from "use-intl";
import { describe, expect, it } from "vitest";
import { Seat } from "../gen/nommie/v1/game_pb";
import { MESSAGES } from "../i18n/messages";
import { SeatPlate } from "./SeatPlate";
import type { SeatView } from "./tableModel";

const t = createTranslator({ locale: "en-GB", messages: MESSAGES["en-GB"] });

function seatView(over: Partial<SeatView> = {}): SeatView {
  return {
    seat: Seat.SEAT_1,
    position: "bottom",
    name: { name: "Sam", ai: false },
    viewer: false,
    ai: null,
    dealer: false,
    toAct: false,
    wonTrick: false,
    bid: null,
    won: null,
    total: 0,
    leading: false,
    result: null,
    ...over,
  };
}

function plate(seat: SeatView): HTMLElement {
  const { container } = render(
    <IntlProvider locale="en-GB" messages={MESSAGES["en-GB"]}>
      <ul>
        <SeatPlate seat={seat} style={{}} />
      </ul>
    </IntlProvider>,
  );
  const li = container.querySelector("li");
  if (!li) throw new Error("no seat");
  return li;
}

const squash = (text: string | null) =>
  (text ?? "").replace(/\s+/g, " ").trim();

/** What a screen reader reads of the seat after its name line. */
function spoken(li: HTMLElement): string {
  const read = (node: Node): string => {
    if (node.nodeType === Node.TEXT_NODE) return node.textContent ?? "";
    if (!(node instanceof HTMLElement)) return "";
    if (node.getAttribute("aria-hidden") === "true") return "";
    return [...node.childNodes].map(read).join("");
  };
  return squash([...li.children].slice(1).map(read).join(" "));
}

describe("what a screen reader is told of a seat", () => {
  const bid = t("table.bid", { n: 3 });

  it.each([
    ["nothing before a bid", {}, []],
    ["the bid", { bid: 3 }, [bid]],
    [
      "the bid and the tricks won",
      { bid: 3, won: 1 },
      [bid, t("table.won", { n: 1 })],
    ],
    [
      "a bid made, and its points",
      { bid: 3, won: 3, result: { made: true, points: 13 } },
      [
        bid,
        t("table.won", { n: 3 }),
        t("table.madeBid"),
        t("table.points", { n: 13 }),
      ],
    ],
    [
      "a bid missed, and its points",
      { bid: 3, won: 1, result: { made: false, points: 1 } },
      [
        bid,
        t("table.won", { n: 1 }),
        t("table.missedBid"),
        t("table.points", { n: 1 }),
      ],
    ],
  ] as [string, Partial<SeatView>, string[]][])(
    "is %s",
    (_what, seat, facts) => {
      // The figures on show are hidden from it, so nothing is read twice.
      expect(spoken(plate(seatView(seat)))).toBe(facts.join(", "));
    },
  );

  it("is who is the viewer, who deals and who is an AI player", () => {
    const own = plate(seatView({ viewer: true, dealer: true }));
    expect(own.textContent).toContain(t("table.you"));
    expect(own.querySelector("abbr")?.getAttribute("title")).toBe(
      t("table.dealer"),
    );
    const ai = plate(seatView({ name: { name: "Bruno", ai: true } }));
    expect(ai.textContent).toContain(t("table.ai"));
  });

  it("is whose turn it is and who won the trick", () => {
    const plain = plate(seatView());
    expect(plain.hasAttribute("aria-current")).toBe(false);
    expect(spoken(plain)).not.toContain(t("table.wonTrick"));

    expect(plate(seatView({ toAct: true })).getAttribute("aria-current")).toBe(
      "true",
    );
    expect(spoken(plate(seatView({ wonTrick: true })))).toContain(
      t("table.wonTrick"),
    );
  });
});
