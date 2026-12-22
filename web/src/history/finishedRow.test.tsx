// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { FinishedGame } from "../gen/nommie/v1/lobby_pb";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { finishedGameEntry } from "../test/finishedGames";
import { ai, human } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** Opens the app at a path, signed in as Ada (user 1), answering the games. */
async function open(
  games: readonly FinishedGame[],
  options: { path?: string; languages?: readonly string[] } = {},
) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    lobby: {
      watchLobby: emptyLobby,
      listFinishedGames: () => ({ games: [...games], nextPageToken: "" }),
    },
  });
  const app = renderApp({
    server,
    path: options.path ?? "/history",
    ...options,
  });
  // The account button's label is in the page's language.
  await screen.findByRole("button", { name: /Ada/ });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
  });
  await act(async () => {
    users.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "w" } },
    });
    await settle();
  });
  return app;
}

/** The row of the game, on the history page. */
async function row(game: FinishedGame, options = {}) {
  await open([game], options);
  return screen.findByRole("article", { name: game.name });
}

const items = (article: HTMLElement) =>
  within(within(article).getByRole("list")).getAllByRole("listitem");

describe("a finished game's row", () => {
  it("is an article named by the game's name, which is a heading in it", async () => {
    const article = await row(finishedGameEntry({ name: "Friday game" }));
    expect(
      within(article).getByRole("heading", { name: "Friday game" }),
    ).toBeTruthy();
  });

  it("is the same row in the lobby's panel, under that panel's heading", async () => {
    await open([finishedGameEntry({ name: "Friday game" })], { path: "/" });
    const panel = await screen.findByRole("region", {
      name: t("lobby.lists.finished.title"),
    });
    const article = await within(panel).findByRole("article", {
      name: "Friday game",
    });
    expect(
      within(article).getByRole("heading", { name: "Friday game" }),
    ).toBeTruthy();
  });

  it("shows Game {id} with the game's id", async () => {
    const article = await row(finishedGameEntry({ gameId: 4207n }));
    expect(
      within(article).getByText(t("lobby.card.game", { id: "4207" })),
    ).toBeTruthy();
  });

  describe("the end", () => {
    const ENDED = Date.UTC(2026, 2, 9, 7, 5, 30);

    it("is a time element holding the instant in ISO 8601 and the date and time formatted for the page's locale", async () => {
      const article = await row(finishedGameEntry({ endedAtMs: ENDED }));
      const time = article.querySelector("time");
      expect(time).not.toBeNull();
      expect(time?.getAttribute("datetime")).toBe(
        new Date(ENDED).toISOString(),
      );
      expect(time?.textContent).toBe(
        new Intl.DateTimeFormat("en-GB", {
          dateStyle: "medium",
          timeStyle: "short",
        }).format(new Date(ENDED)),
      );
    });

    it("is formatted for another page locale", async () => {
      const article = await row(finishedGameEntry({ endedAtMs: ENDED }), {
        languages: ["de-DE"],
      });
      expect(article.querySelector("time")?.textContent).toBe(
        new Intl.DateTimeFormat("de-DE", {
          dateStyle: "medium",
          timeStyle: "short",
        }).format(new Date(ENDED)),
      );
    });

    it("is a dash, with no time element, when the game was sent with no end", async () => {
      const article = await row(finishedGameEntry({ endedAtMs: null }));
      expect(article.querySelector("time")).toBeNull();
      expect(within(article).getByText("–")).toBeTruthy();
    });
  });

  describe("its seats", () => {
    it("are an ordered list of four, the highest score first, level seats in seat order, each with its name and score", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            human(3, "Lee"),
            human(4, "Sam"),
            human(5, "Joe"),
          ],
          scores: [80, 120, 80, 95],
          won: [false, true, false, false],
        }),
      );
      expect(within(article).getByRole("list").tagName).toBe("OL");
      const rows = items(article);
      expect(rows).toHaveLength(4);
      const expected: [string, string][] = [
        ["Lee", "120"],
        ["Joe", "95"],
        ["Kim", "80"],
        ["Sam", "80"],
      ];
      expected.forEach(([name, score], position) => {
        expect(rows[position]?.textContent).toContain(name);
        expect(rows[position]?.textContent).toContain(score);
      });
    });

    it("name an AI player by the name drawn for its seat, however the seats are ranked", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            human(3, "Lee"),
            ai(undefined, { displayName: "Orac" }),
            human(5, "Joe"),
          ],
          scores: [10, 20, 90, 30],
          won: [false, false, true, false],
        }),
      );
      const first = items(article)[0];
      expect(first?.textContent).toContain("Orac");
      expect(
        within(first as HTMLElement).getByText(t("table.ai")),
      ).toBeTruthy();
    });

    it("name an AI player that took a seat by its own name, marked AI", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            ai("Lee", { displayName: "Orac" }),
            human(4, "Sam"),
            human(5, "Joe"),
          ],
          scores: [40, 30, 20, 10],
          won: [true, false, false, false],
        }),
      );
      const second = items(article)[1] as HTMLElement;
      expect(second.textContent).toContain("Orac");
      expect(second.textContent).not.toContain("AI for");
      expect(within(second).getByText(t("table.ai"))).toBeTruthy();
    });

    it("number two seats of one name", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            human(3, "Kim"),
            human(4, "Sam"),
            human(5, "Joe"),
          ],
          scores: [40, 30, 20, 10],
          won: [true, false, false, false],
        }),
      );
      const names = items(article).map((item) => item.textContent);
      expect(names[0]).toContain("Kim");
      expect(names[1]).toContain(
        t("table.repeated", { name: "Kim", count: 2 }),
      );
    });

    it("mark the seat of a human with the player's own user id as you, and no other", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [human(2, "Kim"), human(1, "Ada"), ai(), ai("Ada")],
          scores: [40, 30, 20, 10],
          won: [true, false, false, false],
        }),
      );
      const you = items(article).map(
        (item) => within(item).queryAllByText(t("table.you")).length,
      );
      expect(you).toEqual([0, 1, 0, 0]);
    });

    it("mark nobody as you at a table the player did not sit at", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [human(2, "Kim"), human(3, "Lee"), ai(), ai()],
        }),
      );
      expect(within(article).queryAllByText(t("table.you"))).toHaveLength(0);
    });

    it("name an AI player the same in every language", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            human(3, "Lee"),
            ai(undefined, { displayName: "Orac" }),
            human(5, "Joe"),
          ],
          scores: [10, 20, 90, 30],
          won: [false, false, true, false],
        }),
        { languages: ["fr-FR"] },
      );
      expect(items(article)[0]?.textContent).toContain("Orac");
    });
  });

  describe("the winners", () => {
    const stars = (article: HTMLElement) => within(article).queryAllByText("★");

    it("are marked by a star hidden from assistive technology and the word Winner for it", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            human(3, "Lee"),
            human(4, "Sam"),
            human(5, "Joe"),
          ],
          scores: [50, 120, 70, 90],
          won: [false, true, false, false],
        }),
      );
      const [winner, ...others] = items(article);
      const star = within(winner as HTMLElement).getByText("★");
      expect(star.getAttribute("aria-hidden")).toBe("true");
      expect(
        within(winner as HTMLElement).getByText(t("history.row.winner")),
      ).toBeTruthy();
      expect(winner?.textContent).toContain("Lee");
      for (const other of others) {
        expect(within(other).queryByText("★")).toBeNull();
        expect(within(other).queryByText(t("history.row.winner"))).toBeNull();
      }
    });

    it("are all marked when two won", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            human(3, "Lee"),
            human(4, "Sam"),
            human(5, "Joe"),
          ],
          scores: [100, 100, 50, 40],
          won: [true, true, false, false],
        }),
      );
      expect(stars(article)).toHaveLength(2);
      expect(
        within(article).getAllByText(t("history.row.winner")),
      ).toHaveLength(2);
    });

    it("are marked on no seat when all four won", async () => {
      const article = await row(
        finishedGameEntry({
          scores: [80, 80, 80, 80],
          won: [true, true, true, true],
        }),
      );
      expect(stars(article)).toHaveLength(0);
      expect(within(article).queryByText(t("history.row.winner"))).toBeNull();
    });

    it("are marked on no seat when none won", async () => {
      const article = await row(
        finishedGameEntry({
          scores: [80, 70, 60, 50],
          won: [false, false, false, false],
        }),
      );
      expect(stars(article)).toHaveLength(0);
      expect(within(article).queryByText(t("history.row.winner"))).toBeNull();
    });
  });

  it("holds a link View game to the game's page", async () => {
    const article = await row(finishedGameEntry({ gameId: 4207n }));
    expect(
      within(article)
        .getByRole("link", { name: t("history.row.view") })
        .getAttribute("href"),
    ).toBe("/games/4207");
  });
});
