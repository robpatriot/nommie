// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { createTranslator } from "use-intl";
import { Seat, Trump, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import { MESSAGES } from "../i18n/messages";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import {
  ai,
  cards,
  human,
  playingGame,
  roundResult,
} from "../test/gameSnapshots";
import { renderApp } from "../test/renderApp";

const LOCALES = ["en-GB", "de-DE", "es-ES", "fr-FR", "it-IT"] as const;
type Locale = (typeof LOCALES)[number];

// Seat 1: bid 3, won 1, missed. Seat 2: bid 0, won 1, missed.
// Seat 3: bid 1, won 1, made. Seat 4: bid 0, won 0, made.
const ROUND = roundResult({
  dealer: Seat.SEAT_4,
  bids: [3, 0, 1, 0],
  trump: Trump.HEARTS,
  tricks: [1, 1, 1, 0],
  scores: [1, 1, 11, 10],
  handSize: 3,
  trumpChooser: Seat.SEAT_1,
  made: [false, false, true, true],
});

async function openSheet(locale: Locale) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: { watchGame: games.handler },
  });
  renderApp({ server, path: "/games/7", languages: [locale] });
  await vi.waitFor(() => {
    expect(games.open()).toBe(1);
  });
  const game: GameSnapshot = playingGame({
    seats: [
      human(1, "Sam"),
      ai(undefined, { displayName: "Bruno" }),
      human(3, "Kim"),
      ai(undefined, { displayName: "Dario" }),
    ],
    viewer: Seat.SEAT_1,
    toAct: Seat.SEAT_2,
    hand: cards("7C 9D"),
    completed: [ROUND],
  });
  game.version = 1n;
  await act(async () => {
    games.send({ message: { case: "snapshot", value: game } });
    await settle();
  });
  const t = createTranslator({ locale, messages: MESSAGES[locale] });
  await screen.findByRole("group", { name: t("table.status.label") });
  fireEvent.click(
    screen.getByRole("button", { name: t("table.history.button") }),
  );
  return {
    t,
    dialog: screen.getByRole("dialog", { name: t("table.history.title") }),
  };
}

const KEYS: Record<Locale, string> = {
  "en-GB": "Won / bid, points, total",
  "de-DE": "Stiche / Ansage, Punkte, Gesamt",
  "es-ES": "Bazas / apuesta, puntos, total",
  "fr-FR": "Plis / contrat, points, total",
  "it-IT": "Prese / puntata, punti, totale",
};

describe("the round history's cell order (6)", () => {
  it("shows tricks won, then the bid, in the narrow cell", async () => {
    const { dialog } = await openSheet("en-GB");
    const row = within(dialog)
      .getAllByRole("row")
      .find((each) => within(each).queryAllByRole("cell").length > 0);
    const cells = within(row as HTMLElement).getAllByRole("cell");
    expect(cells).toHaveLength(4);
    const narrow = cells.map((cell) => {
      const hidden = [...cell.querySelectorAll('[aria-hidden="true"]')].filter(
        (each) => /^\d+\/\d+ /.test(each.textContent),
      );
      expect(hidden).toHaveLength(1);
      return hidden[0]?.textContent ?? "";
    });
    expect(narrow[0]).toMatch(/^1\/3 ✗/);
    expect(narrow[1]).toMatch(/^1\/0 ✗/);
    expect(narrow[2]).toMatch(/^1\/1 ✓/);
    expect(narrow[3]).toMatch(/^0\/0 ✓/);
  });

  it("leaves the wide cell and the words a screen reader hears as they were", async () => {
    const { dialog, t } = await openSheet("en-GB");
    const row = within(dialog)
      .getAllByRole("row")
      .find((each) => within(each).queryAllByRole("cell").length > 0);
    const first = within(row as HTMLElement).getAllByRole("cell")[0];
    const wide = [...(first?.querySelectorAll('[aria-hidden="true"]') ?? [])]
      .map((each) => each.textContent)
      .find((text) => text.includes("Bid"));
    expect(wide).toContain(
      `${t("table.bid", { n: 3 })} · ${t("table.won", { n: 1 })}`,
    );
    expect(first).toBeTruthy();
    expect(
      within(row as HTMLElement).getByRole("cell", {
        name: new RegExp(
          `^Bid 3, Won 1, Missed bid, \\+1(?!\\d), Total 1(?!\\d)`,
        ),
      }),
    ).toBe(first);
  });

  for (const locale of LOCALES) {
    it(`reads its key exactly in ${locale}`, async () => {
      const { dialog, t } = await openSheet(locale);
      expect(t("table.history.key")).toBe(KEYS[locale]);
      expect(dialog.textContent).toContain(KEYS[locale]);
    });
  }
});
