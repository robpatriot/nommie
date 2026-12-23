// @vitest-environment jsdom
import { render } from "@testing-library/react";
import { createTranslator, IntlProvider } from "use-intl";
import { describe, expect, it } from "vitest";
import { Seat } from "../gen/nommie/v1/game_pb";
import { MESSAGES } from "../i18n/messages";
import { SeatPlate } from "./SeatPlate";
import type { SeatView } from "./tableModel";

const LOCALES = ["en-GB", "de-DE", "es-ES", "fr-FR", "it-IT"] as const;
type Locale = (typeof LOCALES)[number];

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

function plate(seat: SeatView, locale: Locale = "en-GB"): HTMLElement {
  const { container } = render(
    <IntlProvider locale={locale} messages={MESSAGES[locale]}>
      <ul>
        <SeatPlate seat={seat} style={{}} />
      </ul>
    </IntlProvider>,
  );
  const li = container.querySelector("li");
  if (!li) throw new Error("no seat");
  return li;
}

const words = (locale: Locale) =>
  createTranslator({ locale, messages: MESSAGES[locale] });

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

/** The visible pills: the outermost elements hidden from a screen reader. */
function pills(li: HTMLElement): HTMLElement[] {
  return [...li.querySelectorAll<HTMLElement>('[aria-hidden="true"]')].filter(
    (each) => each.parentElement?.closest('[aria-hidden="true"]') == null,
  );
}

describe("a seat's facts", () => {
  it("has no facts pill and nothing spoken before a bid (1)", () => {
    for (const locale of LOCALES) {
      const li = plate(seatView(), locale);
      expect(pills(li)).toHaveLength(0);
      expect(spoken(li)).toBe("");
    }
  });

  describe("after a bid, before trick play (2)", () => {
    it("has one pill: the word, then the figure alone", () => {
      for (const locale of LOCALES) {
        const t = words(locale);
        for (const bid of [0, 3, 13]) {
          const li = plate(seatView({ bid }), locale);
          const found = pills(li);
          expect(found).toHaveLength(1);
          const pill = found[0] as HTMLElement;
          expect(squash(pill.textContent)).toBe(
            `${t("table.seatBid")} ${String(bid)}`,
          );
          // The word is an element of its own, so that the figure can be
          // shown alone: what is left of the pill is exactly the figure.
          const word = [...pill.querySelectorAll("*")].find(
            (each) => squash(each.textContent) === t("table.seatBid"),
          );
          expect(word).toBeTruthy();
          expect(pill.textContent.replace(word?.textContent ?? "", "")).toBe(
            String(bid),
          );
        }
      }
    });

    it("is read as the bid in words, with no bare figure", () => {
      for (const locale of LOCALES) {
        const t = words(locale);
        const li = plate(seatView({ bid: 3 }), locale);
        expect(spoken(li)).toBe(t("table.bid", { n: 3 }));
      }
    });
  });

  describe("during trick play (3)", () => {
    it("has one pill: the word, then tricks won, then the bid", () => {
      for (const locale of LOCALES) {
        const t = words(locale);
        for (const [bid, won] of [
          [3, 1],
          [0, 0],
          [2, 5],
          [13, 10],
        ] as const) {
          const li = plate(seatView({ bid, won }), locale);
          const found = pills(li);
          expect(found).toHaveLength(1);
          const pill = found[0] as HTMLElement;
          expect(squash(pill.textContent)).toBe(
            `${t("table.seatWon")} ${String(won)}/${String(bid)}`,
          );
          const word = [...pill.querySelectorAll("*")].find(
            (each) => squash(each.textContent) === t("table.seatWon"),
          );
          expect(word).toBeTruthy();
          expect(pill.textContent.replace(word?.textContent ?? "", "")).toBe(
            `${String(won)}/${String(bid)}`,
          );
        }
      }
    });

    it("has no separate bid pill and says the bid in words", () => {
      for (const locale of LOCALES) {
        const t = words(locale);
        const li = plate(seatView({ bid: 3, won: 1 }), locale);
        expect(pills(li)).toHaveLength(1);
        expect(spoken(li)).toBe(
          [t("table.bid", { n: 3 }), t("table.won", { n: 1 })].join(", "),
        );
      }
    });
  });

  describe("at a round's end (4)", () => {
    it("has a won/bid pill with the mark and no word, and a points pill", () => {
      for (const locale of LOCALES) {
        const t = words(locale);
        const cases = [
          { bid: 3, won: 3, made: true, points: 13, text: "3/3 ✓" },
          { bid: 3, won: 1, made: false, points: 1, text: "1/3 ✗" },
          { bid: 0, won: 0, made: true, points: 10, text: "0/0 ✓" },
        ];
        for (const { bid, won, made, points, text } of cases) {
          const li = plate(
            seatView({ bid, won, result: { made, points } }),
            locale,
          );
          const found = pills(li);
          expect(found).toHaveLength(2);
          expect(squash(found[0]?.textContent ?? null)).toBe(text);
          expect(squash(found[1]?.textContent ?? null)).toBe(
            `+${String(points)}`,
          );
          for (const word of [t("table.seatBid"), t("table.seatWon")]) {
            for (const pill of found) {
              expect(pill.textContent).not.toContain(word);
            }
          }
        }
      }
    });

    it("tints the result pill by whether the bid was made", () => {
      const made = plate(
        seatView({ bid: 3, won: 3, result: { made: true, points: 13 } }),
      );
      const missed = plate(
        seatView({ bid: 3, won: 1, result: { made: false, points: 1 } }),
      );
      expect(made.querySelector("[data-made]")?.getAttribute("data-made")).toBe(
        "true",
      );
      expect(
        missed.querySelector("[data-made]")?.getAttribute("data-made"),
      ).toBe("false");
      expect(pills(made)[0]).toBe(made.querySelector("[data-made]"));
      expect(pills(missed)[0]).toBe(missed.querySelector("[data-made]"));
    });
  });

  describe("what a screen reader reads (5)", () => {
    it("reads bid, won, result and points in words at a round's end", () => {
      for (const locale of LOCALES) {
        const t = words(locale);
        const made = plate(
          seatView({ bid: 3, won: 3, result: { made: true, points: 13 } }),
          locale,
        );
        expect(spoken(made)).toBe(
          [
            t("table.bid", { n: 3 }),
            t("table.won", { n: 3 }),
            t("table.madeBid"),
            t("table.points", { n: 13 }),
          ].join(", "),
        );
        const missed = plate(
          seatView({ bid: 3, won: 1, result: { made: false, points: 1 } }),
          locale,
        );
        expect(spoken(missed)).toBe(
          [
            t("table.bid", { n: 3 }),
            t("table.won", { n: 1 }),
            t("table.missedBid"),
            t("table.points", { n: 1 }),
          ].join(", "),
        );
      }
    });

    it("reads in en-GB exactly as the plan words it", () => {
      expect(spoken(plate(seatView({ bid: 3 })))).toBe("Bid 3");
      expect(spoken(plate(seatView({ bid: 3, won: 1 })))).toBe("Bid 3, Won 1");
      expect(
        spoken(
          plate(
            seatView({ bid: 3, won: 3, result: { made: true, points: 13 } }),
          ),
        ),
      ).toBe("Bid 3, Won 3, Made bid, +13");
    });

    it("hides every visible pill from a screen reader, so nothing is read twice", () => {
      const states = [
        seatView({ bid: 3 }),
        seatView({ bid: 3, won: 1 }),
        seatView({ bid: 3, won: 3, result: { made: true, points: 13 } }),
      ];
      for (const state of states) {
        const li = plate(state);
        const found = pills(li);
        expect(found.length).toBeGreaterThan(0);
        // Nothing outside the hidden pills reads as a bare figure pair.
        expect(spoken(li)).not.toMatch(/\d\/\d/);
        expect(spoken(li)).not.toMatch(/[✓✗]/);
      }
    });
  });

  describe("the rest of the seat (8)", () => {
    it("keeps the name, its markers and the dealer marker", () => {
      const li = plate(
        seatView({
          viewer: true,
          dealer: true,
          name: { name: "Sam", ai: false },
          bid: 2,
        }),
      );
      const t = words("en-GB");
      expect(li.textContent).toContain("Sam");
      expect(li.textContent).toContain(t("table.you"));
      const dealer = li.querySelector("abbr");
      expect(dealer?.getAttribute("title")).toBe(t("table.dealer"));
      expect(dealer?.textContent).toBe(t("table.dealerShort"));
      const ai = plate(seatView({ name: { name: "Bruno", ai: true } }));
      expect(ai.textContent).toContain("Bruno");
      expect(ai.textContent).toContain(t("table.ai"));
    });

    it("marks the seat to act and the trick winner", () => {
      const t = words("en-GB");
      const plain = plate(seatView());
      expect(plain.hasAttribute("aria-current")).toBe(false);
      expect(plain.hasAttribute("data-won-trick")).toBe(false);
      expect(plain.textContent).not.toContain(t("table.wonTrick"));

      const acting = plate(seatView({ toAct: true }));
      expect(acting.getAttribute("aria-current")).toBe("true");

      const winner = plate(seatView({ wonTrick: true, bid: 1, won: 1 }));
      expect(winner.getAttribute("data-won-trick")).toBe("true");
      expect(winner.textContent).toContain(t("table.wonTrick"));
    });

    it("keeps the won-the-trick text for a screen reader beside the facts", () => {
      const t = words("en-GB");
      const li = plate(seatView({ wonTrick: true, bid: 1, won: 1 }));
      const heard = spoken(li);
      expect(heard).toContain(t("table.wonTrick"));
      expect(heard).toContain("Bid 1, Won 1");
    });
  });
});
