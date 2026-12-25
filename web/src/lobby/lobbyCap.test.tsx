// @vitest-environment jsdom
import { type MessageInitShape } from "@bufbuild/protobuf";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { LobbyGameSchema } from "../gen/nommie/v1/lobby_pb";
import {
  driveStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { human } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

type ListName = "mine" | "toJoin" | "toWatch";
const CUT_LISTS = ["toJoin", "toWatch"] as const;

/** The signed-in person is Ada, user 1. */
const ME = human(1, "Ada");

const game = (
  id: number,
  name: string,
): MessageInitShape<typeof LobbyGameSchema> => ({
  gameId: BigInt(id),
  name,
  seats: [ME],
});

/** Games named `prefix 1` to `prefix n`, their ids apart by prefix. */
const games = (prefix: string, first: number, n: number) =>
  Array.from({ length: n }, (_, i) =>
    game(first + i, `${prefix} ${String(i + 1)}`),
  );

/** What a lists message holds: how many games each list sends, and totals. */
interface Sent {
  readonly mine?: number;
  readonly join?: number;
  readonly watch?: number;
  readonly joinTotal?: number;
  readonly watchTotal?: number;
}

async function open() {
  const lobby: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    lobby: { watchLobby: lobby.handler, listFinishedGames: noFinishedGames },
  });
  renderApp({ server });
  await screen.findByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
    expect(lobby.open()).toBe(1);
  });
  await act(async () => {
    users.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "w" } },
    });
    await settle();
  });

  let version = 0;
  return {
    async show(sent: Sent) {
      const join = sent.join ?? 0;
      const watch = sent.watch ?? 0;
      version++;
      await act(async () => {
        lobby.send({
          message: {
            case: "lists",
            value: {
              token: `t${String(version)}`,
              myGames: games("Mine", 100, sent.mine ?? 0),
              gamesToJoin: games("Join", 200, join),
              gamesToWatch: games("Watch", 300, watch),
              gamesToJoinTotal: sent.joinTotal ?? join,
              gamesToWatchTotal: sent.watchTotal ?? watch,
            },
          },
        });
        await settle();
      });
    },
  };
}

const panel = (list: ListName) =>
  screen.getByRole("region", { name: t(`lobby.lists.${list}.title`) });

const words = (shown: number, total: number) =>
  t("lobby.lists.newestOnly", { shown, total });

/** Whether a panel holds the line, whatever its numbers. */
const hasLine = (list: ListName) =>
  panel(list).textContent.includes("Showing the newest");

const search = (query: string) => {
  fireEvent.change(screen.getByRole("searchbox"), {
    target: { value: query },
  });
};

const follows = (a: Node, b: Node) =>
  Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

describe("the line of a list cut short", () => {
  it.each([
    ["toJoin", { join: 2, joinTotal: 5 }],
    ["toWatch", { watch: 2, watchTotal: 5 }],
  ] as const)(
    "shows in %s, after its title and before its games, and in no other panel",
    async (list, sent) => {
      const s = await open();
      await s.show({ mine: 1, join: 2, watch: 2, ...sent });

      const region = panel(list);
      const line = within(region).getByText(words(2, 5));
      expect(
        follows(within(region).getByRole("heading", { level: 2 }), line),
      ).toBe(true);
      for (const card of within(region).getAllByRole("article")) {
        expect(follows(line, card)).toBe(true);
      }
      for (const other of ["mine", "toJoin", "toWatch"] as const) {
        expect(hasLine(other), other).toBe(other === list);
      }
    },
  );

  it("reads as agreed in en-GB, the number shown being the number sent", async () => {
    const s = await open();
    await s.show({ join: 2, joinTotal: 5 });
    expect(
      within(panel("toJoin")).getByText(
        "Showing the newest 2 of 5 games. Looking for a friend’s? Ask them for the invite link! 🔗",
      ),
    ).toBeTruthy();
  });

  it("writes a total over a thousand as en-GB does", async () => {
    const s = await open();
    await s.show({ watch: 2, watchTotal: 1341 });
    expect(panel("toWatch").textContent).toContain(" 2 of 1,341 games");
  });

  it("gives each panel its own numbers when both are cut short, and none to My games", async () => {
    const s = await open();
    await s.show({
      mine: 3,
      join: 2,
      joinTotal: 5,
      watch: 1,
      watchTotal: 9,
    });
    expect(within(panel("toJoin")).getByText(words(2, 5))).toBeTruthy();
    expect(within(panel("toWatch")).getByText(words(1, 9))).toBeTruthy();
    expect(hasLine("mine")).toBe(false);
  });

  it("shows when one game more than those sent is counted", async () => {
    const s = await open();
    await s.show({ join: 2, joinTotal: 3 });
    expect(within(panel("toJoin")).getByText(words(2, 3))).toBeTruthy();
  });

  it("does not show when the total equals the number sent", async () => {
    const s = await open();
    await s.show({ mine: 1, join: 2, watch: 2 });
    for (const list of ["mine", ...CUT_LISTS] as const) {
      expect(hasLine(list), list).toBe(false);
    }
  });

  it("does not show for an empty list", async () => {
    const s = await open();
    await s.show({});
    for (const list of CUT_LISTS) {
      expect(
        within(panel(list)).getByText(t(`lobby.lists.${list}.empty`)),
      ).toBeTruthy();
      expect(hasLine(list), list).toBe(false);
    }
  });

  it("does not show before the first lists arrive", async () => {
    await open();
    for (const list of ["mine", ...CUT_LISTS] as const) {
      expect(within(panel(list)).getByText(t("loading"))).toBeTruthy();
      expect(hasLine(list), list).toBe(false);
    }
  });

  it("stays, its numbers unchanged, while a search matches some of the games or none", async () => {
    const s = await open();
    await s.show({ join: 2, joinTotal: 5, watch: 2, watchTotal: 7 });

    search("Join 1");
    expect(within(panel("toJoin")).getAllByRole("article")).toHaveLength(1);
    expect(within(panel("toJoin")).getByText(words(2, 5))).toBeTruthy();
    expect(within(panel("toWatch")).getByText(words(2, 7))).toBeTruthy();

    search("no game is called this");
    for (const [list, total] of [
      ["toJoin", 5],
      ["toWatch", 7],
    ] as const) {
      const region = panel(list);
      const line = within(region).getByText(words(2, total));
      const none = within(region).getByText(t("lobby.search.noMatches"));
      expect(follows(line, none)).toBe(true);
    }
    expect(hasLine("mine")).toBe(false);
  });

  it.each(CUT_LISTS)(
    "follows each new lists message in %s: appears, changes its numbers and goes",
    async (list) => {
      const s = await open();
      const sent = (n: number, total: number): Sent =>
        list === "toJoin"
          ? { join: n, joinTotal: total }
          : { watch: n, watchTotal: total };

      await s.show(sent(2, 2));
      expect(hasLine(list)).toBe(false);

      await s.show(sent(2, 5));
      expect(within(panel(list)).getByText(words(2, 5))).toBeTruthy();

      await s.show(sent(3, 8));
      expect(within(panel(list)).getByText(words(3, 8))).toBeTruthy();
      expect(within(panel(list)).queryByText(words(2, 5))).toBeNull();

      await s.show(sent(3, 3));
      expect(hasLine(list)).toBe(false);

      await s.show(sent(2, 4));
      await s.show({});
      expect(hasLine(list)).toBe(false);
    },
  );
});
