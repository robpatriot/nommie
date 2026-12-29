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
  panel(list).textContent.includes(words(0, 0).split("0")[0] ?? "");

describe("the line of a list cut short", () => {
  it("gives each panel its own numbers when both are cut short, whatever the search, and none to My games", async () => {
    const s = await open();
    await s.show({
      mine: 3,
      join: 2,
      joinTotal: 5,
      watch: 1,
      watchTotal: 9,
    });
    fireEvent.change(screen.getByRole("searchbox"), {
      target: { value: "no game is called this" },
    });
    expect(within(panel("toJoin")).getByText(words(2, 5))).toBeTruthy();
    expect(within(panel("toWatch")).getByText(words(1, 9))).toBeTruthy();
    expect(hasLine("mine")).toBe(false);
  });

  it("does not show when the total equals the number sent", async () => {
    const s = await open();
    await s.show({ mine: 1, join: 2, watch: 2 });
    for (const list of ["mine", ...CUT_LISTS] as const) {
      expect(hasLine(list), list).toBe(false);
    }
  });
});
