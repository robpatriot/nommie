// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { AiDifficulty } from "../gen/nommie/v1/game_pb";
import { driveStreams, type UserStreams } from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { renderApp, t } from "../test/renderApp";

type Answer = () => Promise<{
  offeredAi: {
    personality: string;
    name: string;
    difficulties: AiDifficulty[];
  }[];
}>;

const OFFERS = [
  {
    personality: "reckoner",
    name: "Reckoner",
    difficulties: [AiDifficulty.STRONG],
  },
  {
    personality: "random",
    name: "ServerRandom",
    difficulties: [AiDifficulty.STRONG, AiDifficulty.WEAK],
  },
  {
    personality: "zed",
    name: "Zed",
    difficulties: [AiDifficulty.STRONG],
  },
];

function setup(
  options: {
    answer?: Answer;
  } = {},
) {
  const users: UserStreams = driveStreams();
  const answer: Answer =
    options.answer ?? (() => Promise.resolve({ offeredAi: OFFERS }));
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser() }),
      watchUser: users.handler,
    },
    game: { listAIPlayers: () => answer() },
  });
  const app = renderApp({
    server,
    path: "/guide",
  });
  return {
    ...app,
    server,
    async load() {
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [], token: "w" },
          },
        });
        await settle();
      });
    },
    async flush() {
      await act(async () => {
        await settle();
      });
    },
    listCalls: () =>
      server.received.filter((call) =>
        call.procedure.endsWith("/ListAIPlayers"),
      ),
  };
}

const inertCount = (container: HTMLElement) =>
  container.querySelectorAll("[inert]").length;

describe("the guide's page", () => {
  it("has a level-1 heading and a contents navigation to five sections that exist", async () => {
    const s = setup();
    await s.load();
    expect(
      await screen.findByRole("heading", { level: 1, name: t("guide.title") }),
    ).toBeTruthy();
    const toc = screen.getByRole("navigation", { name: t("guide.toc.title") });
    const hrefs = within(toc)
      .getAllByRole("link")
      .map((link) => link.getAttribute("href"));
    expect(hrefs).toEqual([
      "#rules",
      "#start",
      "#table",
      "#between",
      "#settings",
    ]);
    for (const id of ["rules", "start", "table", "between", "settings"]) {
      expect(document.getElementById(id)).toBeTruthy();
    }
  });
});

describe("the guide's list of AI players", () => {
  it("asks once, and lists the names in the order sent, translating those the language has", async () => {
    const s = setup();
    await s.load();
    await s.flush();
    // The app runs in strict mode, which mounts effects twice, so a first
    // call that the page cancels may precede the one it uses.
    expect(s.listCalls().length).toBeLessThanOrEqual(2);
    const names = ["Reckoner", t("setup.ai.names.random"), "Zed"];
    const sentence = t("guide.start.aiPlayers.available", {
      names: new Intl.ListFormat("en-GB", { type: "conjunction" }).format(
        names,
      ),
    });
    expect(await screen.findByText(sentence)).toBeTruthy();
    expect(sentence).toContain("Reckoner, ");
    expect(sentence).not.toContain("ServerRandom");
  });

  it("shows the guide in full, without the sentence, the AI panel or a toast, when the call fails", async () => {
    const ok = setup();
    await ok.load();
    await ok.flush();
    const withPanel = inertCount(document.body);
    ok.unmount();

    const s = setup({
      answer: () => Promise.reject(serverError(ErrorCode.INTERNAL)),
    });
    await s.load();
    await s.flush();
    expect(
      screen.getByRole("heading", { level: 1, name: t("guide.title") }),
    ).toBeTruthy();
    for (const id of ["rules", "start", "table", "between", "settings"]) {
      expect(document.getElementById(id)).toBeTruthy();
    }
    expect(screen.queryByText(/Reckoner, .* and Zed\./)).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(inertCount(document.body)).toBe(withPanel - 1);
  });
});

describe("the guide's pictures", () => {
  it("are inert and hidden from assistive technology, so nothing in them is reachable", async () => {
    const s = setup();
    await s.load();
    await s.flush();
    const pictures = [...document.querySelectorAll("[inert]")];
    expect(pictures.length).toBeGreaterThan(0);
    for (const picture of pictures) {
      expect(picture.getAttribute("aria-hidden")).toBe("true");
    }
    const focusable = "a[href], button, input, select, textarea, [tabindex]";
    for (const element of document.querySelectorAll(focusable)) {
      const inside = element.closest("[inert]") !== null;
      if (inside) {
        expect(element.closest("[aria-hidden='true']")).not.toBeNull();
      }
    }
    // Nothing in the accessibility tree lies inside a picture.
    for (const element of [
      ...screen.queryAllByRole("link"),
      ...screen.queryAllByRole("button"),
    ]) {
      expect(element.closest("[inert]")).toBeNull();
    }
    expect(
      screen.queryAllByRole("link", {
        name: t("header.nextGame.spoken", { count: "2" }),
      }),
    ).toHaveLength(0);
  });
});
