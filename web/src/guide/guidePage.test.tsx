// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { AiDifficulty } from "../gen/nommie/v1/game_pb";
import { MESSAGES } from "../i18n/messages";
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
    admin?: boolean;
    languages?: string[];
  } = {},
) {
  const users: UserStreams = driveStreams();
  const answer: Answer =
    options.answer ?? (() => Promise.resolve({ offeredAi: OFFERS }));
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ admin: options.admin ?? false }) }),
      watchUser: users.handler,
    },
    game: { listAIPlayers: () => answer() },
  });
  const app = renderApp({
    server,
    path: "/guide",
    languages: options.languages ?? ["en-GB"],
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

  it("puts Lobby / Guide in the trail, Lobby linking to the home address", async () => {
    const s = setup();
    await s.load();
    await screen.findByRole("heading", { level: 1, name: t("guide.title") });
    const trail = screen.getByRole("navigation", {
      name: t("header.trail.label"),
    });
    expect(
      within(trail)
        .getByRole("link", { name: t("header.brand.lobby") })
        .getAttribute("href"),
    ).toBe("/");
    expect(within(trail).getByText(t("header.brand.guide"))).toBeTruthy();
  });

  it.each([false, true])(
    "holds a Guide link to /guide in the brand's menu (admin: %s)",
    async (admin) => {
      const s = setup({ admin });
      await s.load();
      await screen.findByRole("heading", { level: 1, name: t("guide.title") });
      fireEvent.click(
        screen.getByRole("button", { name: t("header.brand.menu") }),
      );
      const link = await screen.findByRole("link", {
        name: t("header.brand.guide"),
      });
      expect(link.getAttribute("href")).toBe("/guide");
    },
  );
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

  it("shows neither the sentence nor the AI panel while the call is pending", async () => {
    const pending = gate();
    const s = setup({
      answer: async () => {
        await pending.released;
        return { offeredAi: OFFERS };
      },
    });
    await s.load();
    await s.flush();
    const before = inertCount(document.body);
    const sentence = /Reckoner, .* and Zed\./;
    expect(screen.queryByText(sentence)).toBeNull();
    expect(screen.queryByText("Reckoner", { selector: "option" })).toBeNull();

    pending.release();
    await s.flush();
    expect(screen.getByText(sentence)).toBeTruthy();
    expect(inertCount(document.body)).toBe(before + 1);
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

  it("show the hand sizes as one image named with the 26 sizes", async () => {
    const s = setup();
    await s.load();
    await s.flush();
    const sizes = [
      13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 2, 2, 2, 3, 4, 5, 6, 7, 8, 9, 10,
      11, 12, 13,
    ];
    expect(sizes).toHaveLength(26);
    const chart = screen.getByRole("img", {
      name: t("guide.rules.rounds.chart", { sizes: sizes.join(", ") }),
    });
    expect(chart.closest("[inert]")).toBeNull();
    expect(chart.closest("[aria-hidden='true']")).toBeNull();
  });
});

describe.each(["en-GB", "de-DE", "fr-FR"] as const)(
  "the guide in %s",
  (locale) => {
    const tl = createTranslator({ locale, messages: MESSAGES[locale] });

    function topic(title: string): HTMLElement {
      const heading = screen.getByRole("heading", { level: 3, name: title });
      const parent = heading.parentElement;
      if (!parent) throw new Error("the topic has no container");
      return parent;
    }

    it("names the app's controls as its own screens do", async () => {
      const s = setup({ languages: [locale] });
      await s.load();
      await screen.findByRole("heading", {
        level: 1,
        name: tl("guide.title"),
      });
      expect(topic(tl("guide.start.lobby.title")).textContent).toContain(
        tl("lobby.create"),
      );
      const starting = topic(tl("guide.start.startingGame.title")).textContent;
      expect(starting).toContain(tl("setup.ready.mark"));
      expect(starting).toContain(tl("setup.start.button"));
      expect(topic(tl("guide.table.playerHand.title")).textContent).toContain(
        tl("table.play.button"),
      );
      expect(topic(tl("guide.table.trickArea.title")).textContent).toContain(
        tl("table.lastTrick.title"),
      );
    });

    it("lists the keyboard keys as five rows, with kbd keys and real text", async () => {
      const s = setup({ languages: [locale] });
      await s.load();
      await s.flush();
      const section = topic(tl("guide.table.keyboard.title"));
      const lists = [...section.querySelectorAll("dl")];
      expect(lists).toHaveLength(1);
      const list = lists[0] as HTMLElement;
      expect(list.closest("[inert]")).toBeNull();
      expect(list.closest("[aria-hidden='true']")).toBeNull();

      const rows = ["move", "press", "bid", "close", "skip"] as const;
      const terms = [...list.querySelectorAll("dt")];
      const definitions = [...list.querySelectorAll("dd")];
      expect(terms).toHaveLength(rows.length);
      expect(definitions).toHaveLength(rows.length);
      rows.forEach((row, i) => {
        const term = terms[i] as HTMLElement;
        const raw = tl.raw(`guide.table.keyboard.${row}.keys`) as string;
        const expectedKeys = [...raw.matchAll(/<k>(.*?)<\/k>/g)].map(
          (m) => m[1],
        );
        const kbds = [...term.querySelectorAll("kbd")].map(
          (k) => k.textContent,
        );
        expect(kbds).toEqual(expectedKeys);
        expect(
          (definitions[i] as HTMLElement).textContent.trim().length,
        ).toBeGreaterThan(0);
      });
      expect((definitions[1] as HTMLElement).textContent).toContain(
        tl("table.panel.trump.confirm"),
      );
    });

    it("joins the AI players as a list in its language", async () => {
      const s = setup({ languages: [locale] });
      await s.load();
      await s.flush();
      const names = ["Reckoner", tl("setup.ai.names.random"), "Zed"];
      const sentence = tl("guide.start.aiPlayers.available", {
        names: new Intl.ListFormat(locale, { type: "conjunction" }).format(
          names,
        ),
      });
      expect(await screen.findByText(sentence)).toBeTruthy();
    });
  },
);
