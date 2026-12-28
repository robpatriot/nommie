// @vitest-environment jsdom
// The page's group is no control, so having the focus there does not count as
// the person having put it somewhere else.
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/apiError";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, someSettings } from "../test/fakeServer";
import { finishedGameEntry, noFinishedGames } from "../test/finishedGames";
import { human } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const flush = () =>
  act(async () => {
    await settle();
  });

/** Holds an answer until a test lets it go. */
function gate() {
  let release: () => void = () => undefined;
  const released = new Promise<void>((resolve) => {
    release = resolve;
  });
  return {
    released,
    release: () => {
      release();
    },
  };
}

/** Puts the focus on the element that holds the page, as a press there does. */
function focusPage(name: string) {
  const page = screen.getByRole("group", { name });
  act(() => {
    page.focus();
  });
  expect(document.activeElement).toBe(page);
}

async function loaded(users: UserStreams) {
  await screen.findByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
  });
  await flush();
}

const finished = (id: number, name: string) =>
  finishedGameEntry({
    gameId: BigInt(id),
    name,
    seats: [human(1, "Ada"), human(2, "Kim"), human(3, "Lee"), human(4, "Sam")],
  });

describe("the last page of a list arriving while the page has the focus", () => {
  it("puts the focus on the first game added", async () => {
    const users: UserStreams = driveStreams();
    const last = gate();
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      lobby: {
        listFinishedGames: async (request) => {
          if (request.pageToken === "") {
            return { games: [finished(1, "Alpha")], nextPageToken: "p2" };
          }
          await last.released;
          return {
            games: [finished(2, "Bravo"), finished(3, "Charlie")],
            nextPageToken: "",
          };
        },
      },
    });
    renderApp({ server, path: "/history" });
    await loaded(users);
    await screen.findByRole("article", { name: "Alpha" });

    // A press by a pointer that gives the button no focus.
    const showMore = screen.getByRole("button", {
      name: t("history.showMore"),
    });
    fireEvent.click(showMore, { detail: 1 });
    await flush();
    expect(document.activeElement).not.toBe(showMore);
    focusPage(t("header.history"));

    last.release();
    await flush();
    expect(document.activeElement).toBe(
      within(screen.getByRole("article", { name: "Bravo" })).getByRole("link", {
        name: t("history.row.view"),
      }),
    );
  });
});

describe("signing out everywhere failing while the page has the focus", () => {
  it("returns the focus to the card's button, the dialog cancelled", async () => {
    const users: UserStreams = driveStreams();
    let fail: () => void = () => undefined;
    const server = createFakeServer({
      user: {
        getMe: () => ({ user: aUser(), settings: someSettings() }),
        watchUser: users.handler,
      },
      lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    });
    renderApp({
      server,
      path: "/settings",
      signOutEverywhere: () =>
        new Promise<void>((_resolve, reject) => {
          fail = () => {
            reject(
              new ApiError(
                "SERVICE_UNAVAILABLE",
                {},
                "fedcba9876543210fedcba9876543210",
              ),
            );
          };
        }),
    });
    await loaded(users);
    const press = async (name: string) => {
      const button = screen.getByRole("button", { name });
      button.focus();
      fireEvent.click(button);
      await flush();
      return button;
    };

    const cardButton = await press(t("settings.signOutEverywhere.button"));
    const confirm = within(screen.getByRole("dialog")).getByRole("button", {
      name: t("settings.signOutEverywhere.button"),
    });
    fireEvent.click(confirm);
    await flush();
    await press(t("settings.signOutEverywhere.cancel"));
    expect(screen.queryByRole("dialog")).toBeNull();
    focusPage(t("header.settings"));

    fail();
    await flush();
    expect(document.activeElement).toBe(cardButton);
  });
});
