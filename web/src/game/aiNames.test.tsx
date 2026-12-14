// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { describe, expect, it, vi } from "vitest";
import {
  AiDifficulty,
  Seat,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import { MESSAGES } from "../i18n/messages";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import {
  ai,
  biddingGame,
  finishedGame,
  human,
  pregameGame,
} from "../test/gameSnapshots";
import { renderApp } from "../test/renderApp";

type Language = keyof typeof MESSAGES;
const LANGUAGES = Object.keys(MESSAGES) as Language[];

const tl = (language: Language) =>
  createTranslator({ locale: language, messages: MESSAGES[language] });

function setup(language: Language = "en-GB") {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const accepted = () => ({ version: 0n });
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      addAI: accepted,
      changeAI: accepted,
    },
  });
  const app = renderApp({ server, path: "/games/7", languages: [language] });
  return {
    ...app,
    async show(game: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      game.version = 1n;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
      await screen.findByRole("main");
    },
    requests: (procedure: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${procedure}`))
        .map((call) => call.message),
    async settled() {
      await act(async () => {
        await settle();
      });
    },
  };
}

const SAM = human(1, "Sam");
const ZED = {
  personality: "zed",
  name: "Zed",
  difficulties: [AiDifficulty.WEAK],
};
const RANDOM_OFFER = {
  personality: "random",
  name: "Random",
  difficulties: [AiDifficulty.STRONG, AiDifficulty.MEDIUM, AiDifficulty.WEAK],
};
const RECKONER_OFFER = {
  personality: "reckoner",
  name: "Reckoner",
  difficulties: [AiDifficulty.STRONG],
};

/** Words of the random player in each language, as the specification gives them. */
const RANDOM_WORDS: Record<string, string> = {
  "en-GB": "Random",
  "de-DE": "Zufällig",
  "es-ES": "Aleatorio",
  "fr-FR": "Aléatoire",
  "it-IT": "Casuale",
};

function menus(): HTMLSelectElement[] {
  return screen.getAllByRole<HTMLSelectElement>("combobox");
}
const optionWords = (el: HTMLSelectElement) =>
  [...el.options].map((option) => option.textContent);

function rowOf(language: Language, n: number): HTMLElement {
  const title = tl(language)("setup.seats.title");
  const parent = screen.getByRole("heading", { name: title }).parentElement;
  const rows = within(parent as HTMLElement).getByRole("list");
  const found = rows.children[n - 1];
  if (!(found instanceof HTMLElement)) throw new Error(`no row ${String(n)}`);
  return found;
}

describe("the menu of an AI seat (criteria 12, 13)", () => {
  it("lists the entries of offered_ai in order, an unknown one by its name", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), null, null],
        viewer: Seat.SEAT_1,
        offered: [ZED, RANDOM_OFFER, RECKONER_OFFER],
      }),
    );
    expect(optionWords(menus()[0] as HTMLSelectElement)).toEqual([
      "Zed",
      RANDOM_WORDS["en-GB"],
      "Reckoner",
    ]);
  });

  it("sends ChangeAI with the unknown entry's label and its weak difficulty", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), null, null],
        viewer: Seat.SEAT_1,
        offered: [RECKONER_OFFER, ZED],
      }),
    );
    const el = menus()[0] as HTMLSelectElement;
    const option = [...el.options].find((o) => o.textContent === "Zed");
    if (!option) throw new Error("no Zed option");
    fireEvent.change(el, { target: { value: option.value } });
    await room.settled();
    const calls = room.requests("ChangeAI");
    expect(calls).toHaveLength(1);
    expect(calls[0]).toMatchObject({
      seat: Seat.SEAT_2,
      personality: "zed",
      difficulty: AiDifficulty.WEAK,
    });
  });

  it("sends the first of the chosen entry's difficulties", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), null, null],
        viewer: Seat.SEAT_1,
        offered: [
          RECKONER_OFFER,
          {
            personality: "random",
            name: "Random",
            difficulties: [AiDifficulty.MEDIUM, AiDifficulty.STRONG],
          },
        ],
      }),
    );
    const el = menus()[0] as HTMLSelectElement;
    fireEvent.change(el, { target: { value: "random" } });
    await room.settled();
    expect(room.requests("ChangeAI")[0]).toMatchObject({
      personality: "random",
      difficulty: AiDifficulty.MEDIUM,
    });
  });
});

describe("Add AI player (criterion 14)", () => {
  it("sends the first entry's label and its first difficulty", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, null, null, null],
        viewer: Seat.SEAT_1,
        offered: [
          {
            personality: "zed",
            name: "Zed",
            difficulties: [AiDifficulty.WEAK, AiDifficulty.STRONG],
          },
          RECKONER_OFFER,
        ],
      }),
    );
    fireEvent.click(
      screen.getByRole("button", { name: tl("en-GB")("setup.ai.add") }),
    );
    await room.settled();
    const calls = room.requests("AddAI");
    expect(calls).toHaveLength(1);
    expect(calls[0]).toMatchObject({
      gameId: 7n,
      personality: "zed",
      difficulty: AiDifficulty.WEAK,
    });
  });

  it("is disabled when the offered list is empty", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, null, null, null],
        viewer: Seat.SEAT_1,
        offered: [],
      }),
    );
    const button = screen.getByRole<HTMLButtonElement>("button", {
      name: tl("en-GB")("setup.ai.add"),
    });
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    await room.settled();
    expect(room.requests("AddAI")).toHaveLength(0);
  });
});

describe("a seat that is no longer offered (criterion 15)", () => {
  it("shows 'No longer available' selected and disabled, the offered entries below it", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(undefined, { personality: "retired", name: "" })],
        unoffered: [Seat.SEAT_2],
        viewer: Seat.SEAT_1,
        offered: [ZED, RECKONER_OFFER],
      }),
    );
    const el = menus()[0] as HTMLSelectElement;
    expect(optionWords(el)).toEqual([
      tl("en-GB")("setup.ai.player.unavailable"),
      "Zed",
      "Reckoner",
    ]);
    expect(el.selectedOptions[0]?.textContent).toBe(
      tl("en-GB")("setup.ai.player.unavailable"),
    );
    expect(el.selectedOptions[0]?.disabled).toBe(true);
  });
});

describe("the line under an AI seat (criteria 16, 17)", () => {
  it.each(LANGUAGES)(
    "reads the random player's translated name and Reckoner's own name in %s, in the menu and the line",
    async (language) => {
      const room = setup(language);
      await room.show(
        pregameGame({
          seats: [
            SAM,
            ai(undefined, { personality: "random", name: "Random" }),
            ai(undefined, { personality: "reckoner", name: "Reckoner" }),
            ai(undefined, { personality: "zed", name: "Zed" }),
          ],
          viewer: Seat.SEAT_1,
          offered: [RECKONER_OFFER, RANDOM_OFFER, ZED],
        }),
      );
      const random = RANDOM_WORDS[language] as string;
      const t = tl(language);
      expect(
        within(rowOf(language, 2)).getByText(
          t("setup.ai.player.versioned", { name: random, version: "1.0" }),
        ),
      ).toBeTruthy();
      expect(
        within(rowOf(language, 3)).getByText(
          t("setup.ai.player.versioned", { name: "Reckoner", version: "1.0" }),
        ),
      ).toBeTruthy();
      expect(
        within(rowOf(language, 4)).getByText(
          t("setup.ai.player.versioned", { name: "Zed", version: "1.0" }),
        ),
      ).toBeTruthy();
      for (const el of menus()) {
        expect(optionWords(el)).toEqual(["Reckoner", random, "Zed"]);
      }
    },
  );

  it("shows no line for a seat with an empty name and no message", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(undefined, { personality: "retired", name: "" })],
        viewer: Seat.SEAT_1,
      }),
    );
    expect(rowOf("en-GB", 2).textContent).not.toMatch(/\d+\.\d+/);
  });

  it.each([
    ["with a name", "Retired"],
    ["with no name", ""],
  ])(
    "keeps 'No longer available' for an unoffered seat %s",
    async (_n, name) => {
      const room = setup();
      await room.show(
        pregameGame({
          seats: [SAM, ai(undefined, { personality: "retired", name })],
          unoffered: [Seat.SEAT_2],
          viewer: Seat.SEAT_1,
        }),
      );
      const row = rowOf("en-GB", 2);
      expect(
        within(row).getByText(tl("en-GB")("setup.ai.player.unavailable")),
      ).toBeTruthy();
      expect(row.textContent).not.toMatch(/\d+\.\d+/);
    },
  );

  it.each(LANGUAGES)(
    "reads the seat's name in the scores panel at the table in %s",
    async (language) => {
      const room = setup(language);
      await room.show(
        biddingGame({
          seats: [
            SAM,
            ai(undefined, { personality: "random", name: "Random" }),
            ai(undefined, { personality: "zed", name: "Zed" }),
            ai(undefined, { personality: "retired", name: "" }),
          ],
          viewer: Seat.SEAT_1,
        }),
      );
      const t = tl(language);
      const scores = screen.getByRole("table", { name: t("table.scores") });
      const random = RANDOM_WORDS[language] as string;
      expect(
        within(scores).getByText(
          t("setup.ai.player.versioned", { name: random, version: "1.0" }),
        ),
      ).toBeTruthy();
      expect(
        within(scores).getByText(
          t("setup.ai.player.versioned", { name: "Zed", version: "1.0" }),
        ),
      ).toBeTruthy();
      const versioned = within(scores)
        .getAllByRole("row")
        .filter((row) => /\d+\.\d+/.test(row.textContent));
      expect(versioned).toHaveLength(2);
    },
  );

  it.each(LANGUAGES)(
    "reads the seat's name on Game Over in %s",
    async (language) => {
      const room = setup(language);
      await room.show(
        finishedGame({
          seats: [
            SAM,
            ai(undefined, { personality: "random", name: "Random" }),
            ai(undefined, { personality: "reckoner", name: "Reckoner" }),
            ai(undefined, { personality: "zed", name: "Zed" }),
          ],
          viewer: Seat.SEAT_1,
        }),
      );
      const t = tl(language);
      const scores = screen.getByRole("table", { name: t("table.scores") });
      for (const name of [
        RANDOM_WORDS[language] as string,
        "Reckoner",
        "Zed",
      ]) {
        expect(
          within(scores).getByText(
            t("setup.ai.player.versioned", { name, version: "1.0" }),
          ),
        ).toBeTruthy();
      }
    },
  );
});

describe("the message files (criterion 17)", () => {
  it.each(LANGUAGES)(
    "%s holds names.random and no player messages for the removed keys",
    (language) => {
      const messages = MESSAGES[language] as unknown as {
        setup: { ai: { names: Record<string, string>; player: object } };
      };
      expect(messages.setup.ai.names["random"]).toBe(RANDOM_WORDS[language]);
      expect(messages.setup.ai.names).not.toHaveProperty("reckoner");
      expect(messages.setup.ai.player).not.toHaveProperty("reckoner");
      expect(messages.setup.ai.player).not.toHaveProperty("random");
    },
  );

  it("holds exactly five languages", () => {
    expect(LANGUAGES.slice().sort()).toEqual(
      ["de-DE", "en-GB", "es-ES", "fr-FR", "it-IT"].sort(),
    );
  });
});
