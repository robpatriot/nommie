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

/** Opens the history page, signed in as Ada (user 1), answering the games. */
async function open(games: readonly FinishedGame[]) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    lobby: {
      watchLobby: emptyLobby,
      listFinishedGames: () => ({ games: [...games], nextPageToken: "" }),
    },
  });
  renderApp({
    server,
    path: "/history",
  });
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
}

/** The row of the game, on the history page. */
async function row(game: FinishedGame) {
  await open([game]);
  return screen.findByRole("article", { name: game.name });
}

const items = (article: HTMLElement) =>
  within(within(article).getByRole("list")).getAllByRole("listitem");

describe("a finished game's row", () => {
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
  });

  describe("its seats", () => {
    it("are an ordered list of four, each with its name and score", async () => {
      const article = await row(
        finishedGameEntry({
          seats: [
            human(2, "Kim"),
            human(3, "Lee"),
            human(4, "Sam"),
            human(5, "Joe"),
          ],
          scores: [120, 95, 80, 60],
          won: [true, false, false, false],
        }),
      );
      expect(within(article).getByRole("list").tagName).toBe("OL");
      const rows = items(article);
      expect(rows).toHaveLength(4);
      const expected: [string, string][] = [
        ["Kim", "120"],
        ["Lee", "95"],
        ["Sam", "80"],
        ["Joe", "60"],
      ];
      expected.forEach(([name, score], position) => {
        expect(rows[position]?.textContent).toContain(name);
        expect(rows[position]?.textContent).toContain(score);
      });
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
  });

  describe("the winners", () => {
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
