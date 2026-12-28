// @vitest-environment jsdom
import { act, fireEvent, screen } from "@testing-library/react";
import { useEffect, useRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

// A page that places the focus itself as it first shows. No real page does so
// before it has its data, so one stands in for the settings.
vi.mock("../settings/SettingsPage", () => ({
  SettingsPage: function TakesFocus() {
    const input = useRef<HTMLInputElement>(null);
    useEffect(() => {
      input.current?.focus();
    }, []);
    return <input ref={input} />;
  },
}));

afterEach(() => {
  vi.restoreAllMocks();
});

describe("moving to a page that places the focus itself", () => {
  it("leaves the focus where the page put it", async () => {
    const focusCalls = vi.spyOn(HTMLElement.prototype, "focus");
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    });
    renderApp({ server, path: "/" });
    const account = await screen.findByRole("button", {
      name: t("header.account.menu", { name: "Ada" }),
    });

    fireEvent.click(account);
    const link = screen.getByRole("link", { name: t("header.settings") });
    link.focus();
    fireEvent.click(link);
    await act(async () => {
      await settle();
    });

    expect(document.activeElement).toBe(screen.getByRole("textbox"));
    expect(focusCalls.mock.contexts).not.toContain(
      screen.getByRole("group", { name: t("header.settings") }),
    );
  });
});
