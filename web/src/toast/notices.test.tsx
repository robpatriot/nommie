// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

afterEach(() => {
  Reflect.deleteProperty(navigator, "clipboard");
});

/** The setup screen of game 7, from which a notice and an error can be raised. */
async function setup() {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser() }),
      watchUser: users.handler,
    },
    game: {
      watchGame: games.handler,
      setReady: () => {
        throw serverError(ErrorCode.INTERNAL);
      },
    },
  });
  const app = renderApp({ server, path: "/games/7" });
  await vi.waitFor(() => {
    expect(games.open()).toBe(1);
  });
  const game: GameSnapshot = pregameGame({ viewer: Seat.SEAT_1 });
  game.version = 1n;
  await act(async () => {
    games.send({ message: { case: "snapshot", value: game } });
    await settle();
  });
  await screen.findByText(t("setup.kicker"));
  return { ...app, games };
}

function copyWorks(works: boolean) {
  const writeText = vi.fn(() =>
    works ? Promise.resolve() : Promise.reject(new Error("denied")),
  );
  Object.defineProperty(navigator, "clipboard", {
    value: { writeText },
    configurable: true,
  });
}

async function copy() {
  fireEvent.click(
    screen.getByRole("button", { name: t("setup.actions.copy") }),
  );
  await act(async () => {
    await settle();
  });
}

const notice = (text: string) =>
  screen
    .queryAllByRole("status")
    .find((each) => each.textContent.includes(text)) ?? null;

describe("notices", () => {
  it("appear in the toasts' corner with a dismiss button, announced politely", async () => {
    copyWorks(true);
    await setup();
    await copy();

    const shown = notice(t("notice.linkCopied"));
    expect(shown).not.toBeNull();
    const corner = screen.getByRole("region", { name: t("toast.region") });
    expect(corner.contains(shown)).toBe(true);
    expect(
      within(shown as HTMLElement).getByRole("button", {
        name: t("toast.dismiss"),
      }),
    ).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("go by themselves five seconds after they appeared, by the app's clock", async () => {
    copyWorks(true);
    const room = await setup();
    await copy();

    await act(() => room.clock.advance(4999));
    expect(notice(t("notice.linkCopied"))).not.toBeNull();
    await act(() => room.clock.advance(1));
    expect(notice(t("notice.linkCopied"))).toBeNull();
  });

  it("each go five seconds after its own appearing", async () => {
    copyWorks(true);
    const room = await setup();
    await copy();
    await act(() => room.clock.advance(3000));
    copyWorks(false);
    await copy();
    expect(notice(t("notice.linkCopied"))).not.toBeNull();
    expect(notice(t("notice.linkNotCopied"))).not.toBeNull();

    await act(() => room.clock.advance(2000));
    expect(notice(t("notice.linkCopied"))).toBeNull();
    expect(notice(t("notice.linkNotCopied"))).not.toBeNull();
    await act(() => room.clock.advance(3000));
    expect(notice(t("notice.linkNotCopied"))).toBeNull();
  });

  it("go at once when dismissed, and do not come back", async () => {
    copyWorks(true);
    const room = await setup();
    await copy();

    fireEvent.click(
      within(notice(t("notice.linkCopied")) as HTMLElement).getByRole(
        "button",
        { name: t("toast.dismiss") },
      ),
    );
    expect(notice(t("notice.linkCopied"))).toBeNull();
    await act(() => room.clock.advance(10_000));
    expect(notice(t("notice.linkCopied"))).toBeNull();
  });

  it("leave an error toast, an alert, where it is: it stays until dismissed", async () => {
    copyWorks(true);
    const room = await setup();
    await copy();
    fireEvent.click(
      screen.getByRole("button", { name: t("setup.ready.mark") }),
    );
    await act(async () => {
      await settle();
    });
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain(t("errors.INTERNAL"));

    await act(() => room.clock.advance(60_000));
    expect(notice(t("notice.linkCopied"))).toBeNull();
    expect(screen.getByRole("alert")).toBe(alert);
  });
});
