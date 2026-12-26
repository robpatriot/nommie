// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { JoinOption, type Occupant } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { ai, human } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** The text of the Host tile of the one card, as Ada, user 1, sees it. */
async function hostTile(seats: Occupant[], host: bigint): Promise<string> {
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
    expect(lobby.open()).toBe(1);
  });
  await act(async () => {
    lobby.send({
      message: {
        case: "lists",
        value: {
          token: "t",
          gamesToWatch: [
            {
              gameId: 1n,
              name: "Table",
              hostUserId: host,
              seats,
              join: JoinOption.FREE_SEAT,
            },
          ],
        },
      },
    });
    await settle();
  });
  const card = screen.getByRole("article", { name: "Table" });
  const label = t("lobby.card.host");
  return (
    within(card)
      .getByText(label)
      .parentElement?.textContent.slice(label.length) ?? ""
  );
}

const numbered = (name: string, count: number) =>
  t("table.repeated", { name, count });

describe("the Host tile", () => {
  it("numbers a host whose name is shared, as the host's seat does", async () => {
    expect(
      await hostTile(
        [human(2, "Kim"), human(3, "Kim"), human(4, "Lee"), ai()],
        3n,
      ),
    ).toBe(numbered("Kim", 2));
  });

  it("numbers the viewer's own shared name, with you", async () => {
    expect(
      await hostTile([human(2, "Ada"), human(1, "Ada"), ai(), ai()], 1n),
    ).toBe(`${numbered("Ada", 2)}${t("table.you")}`);
  });

  it("leaves a host's name bare when only an AI player shares it", async () => {
    expect(
      await hostTile(
        [ai(undefined, { displayName: "Kim" }), human(3, "Kim"), ai(), ai()],
        3n,
      ),
    ).toBe("Kim");
  });
});
