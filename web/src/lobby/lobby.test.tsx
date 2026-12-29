// @vitest-environment jsdom
import { type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  JoinOption,
  OccupantSchema,
  type Occupant,
} from "../gen/nommie/v1/game_pb";
import type { LobbyGameSchema } from "../gen/nommie/v1/lobby_pb";
import { INDICATOR_DELAY_MS } from "../live/timings";
import {
  driveStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { FAKE_CLOCK_START_MS, settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { ai, human } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";
import { create } from "@bufbuild/protobuf";

const MINUTE = 60_000;

/** The signed-in person is Ada, user 1. */
const ME = human(1, "Ada");

const FREE = null;

interface Entry {
  readonly id: bigint;
  readonly name: string;
  readonly started?: boolean;
  readonly host?: number;
  /** Up to four seats; a missing or null one is free. */
  readonly seats?: readonly (Occupant | null)[];
  readonly join?: JoinOption;
  /** How long before the fake clock's start the game was created. */
  readonly ago?: number;
}

function entry(e: Entry): MessageInitShape<typeof LobbyGameSchema> {
  return {
    gameId: e.id,
    name: e.name,
    started: e.started ?? false,
    hostUserId: BigInt(e.host ?? 0),
    seats: Array.from(
      { length: 4 },
      (_, index) => e.seats?.[index] ?? create(OccupantSchema, {}),
    ),
    join: e.join ?? JoinOption.FREE_SEAT,
    createdAt: timestampFromMs(FAKE_CLOCK_START_MS - (e.ago ?? 0)),
  };
}

interface Lists {
  readonly mine?: readonly Entry[];
  readonly join?: readonly Entry[];
  readonly watch?: readonly Entry[];
  readonly token?: string;
  /** The server's totals, over every game; zero unless given. */
  readonly gamesToJoinTotal?: number;
  readonly gamesToWatchTotal?: number;
  readonly freeSeatsTotal?: number;
}

function setup(options: { path?: string } = {}) {
  const lobby: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: { watchGame: games.handler },
    lobby: { watchLobby: lobby.handler, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server, path: options.path });

  return {
    ...app,
    server,
    lobby,
    users,
    games,
    /** Waits for the app to load, and gives the user stream its first list. */
    async load(waiting: readonly bigint[] = []) {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [...waiting], token: "w" },
          },
        });
        await settle();
      });
    },
    /** Sends the lobby's lists on its open stream. */
    async show(lists: Lists) {
      await vi.waitFor(() => {
        expect(lobby.open()).toBe(1);
      });
      await act(async () => {
        lobby.send({
          message: {
            case: "lists",
            value: {
              token: lists.token ?? "t",
              myGames: (lists.mine ?? []).map(entry),
              gamesToJoin: (lists.join ?? []).map(entry),
              gamesToWatch: (lists.watch ?? []).map(entry),
              gamesToJoinTotal: lists.gamesToJoinTotal,
              gamesToWatchTotal: lists.gamesToWatchTotal,
              freeSeatsTotal: lists.freeSeatsTotal,
            },
          },
        });
        await settle();
      });
    },
    async advance(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    /** The calls received, by method name. */
    calls: (method: string) =>
      server.received.filter((call) => call.procedure.endsWith(`/${method}`)),
  };
}

const article = (name: string) => screen.getByRole("article", { name });
const panel = (list: "mine" | "toJoin" | "toWatch") =>
  screen.getByRole("region", { name: t(`lobby.lists.${list}.title`) });
const namesIn = (region: HTMLElement) =>
  within(region)
    .queryAllByRole("article")
    .map((each) => each.getAttribute("aria-labelledby"))
    .map((id) => (id ? (document.getElementById(id)?.textContent ?? "") : ""));

/** What a tile of a card shows: the text beside its label. */
function tile(card: HTMLElement, label: string): string {
  const term = within(card).getByText(label);
  return term.parentElement?.textContent.slice(label.length) ?? "";
}

describe("the lobby page", () => {
  it("shows at the home address, with one stream open that asks for everything", async () => {
    const s = setup();
    await s.load();
    expect(
      await screen.findByRole("heading", { name: t("lobby.hero.title") }),
    ).toBeTruthy();
    await s.show({});
    expect(s.lobby.open()).toBe(1);
    expect(s.lobby.requests.map((r) => r.lastToken)).toEqual([""]);
  });

  it("closes its stream on leaving, and opens a new one, asking for everything, on returning", async () => {
    const s = setup();
    await s.load();
    await s.show({
      mine: [{ id: 7n, name: "Table", seats: [ME], host: 9 }],
      token: "first",
    });

    fireEvent.click(
      screen.getByRole("link", { name: t("lobby.actions.goToGame") }),
    );
    await s.advance(0);
    expect(s.lobby.open()).toBe(0);
    expect(s.lobby.requests).toHaveLength(1);

    const banner = screen.getByRole("banner");
    fireEvent.click(
      within(banner).getByRole("link", { name: t("header.brand.lobby") }),
    );
    await s.advance(0);
    expect(s.lobby.requests.map((r) => r.lastToken)).toEqual(["", ""]);
    expect(s.lobby.open()).toBe(1);
  });

  it("replaces all three lists at each lists message", async () => {
    const s = setup();
    await s.load();
    await s.show({
      mine: [{ id: 1n, name: "Mine", seats: [ME] }],
      join: [{ id: 2n, name: "Joinable" }],
      watch: [{ id: 3n, name: "Watchable", started: true }],
    });
    expect(screen.getByRole("article", { name: "Mine" })).toBeTruthy();

    await s.show({ join: [{ id: 4n, name: "Fresh" }], token: "t2" });
    expect(screen.queryByRole("article", { name: "Mine" })).toBeNull();
    expect(screen.queryByRole("article", { name: "Joinable" })).toBeNull();
    expect(screen.queryByRole("article", { name: "Watchable" })).toBeNull();
    expect(screen.getByRole("article", { name: "Fresh" })).toBeTruthy();
  });

  it("opens another stream, sent the token held, when a heartbeat names another token", async () => {
    const s = setup();
    await s.load();
    await s.show({ token: "held" });
    await act(async () => {
      s.lobby.send({
        message: { case: "heartbeat", value: { token: "other" } },
      });
      await settle();
    });
    await s.advance(0);
    expect(s.lobby.requests.map((r) => r.lastToken)).toEqual(["", "held"]);
  });

  describe("before the first lists", () => {
    it("shows the loading line in each panel and a dash in each stat card", async () => {
      const s = setup();
      await s.load();
      await screen.findByRole("heading", { name: t("lobby.hero.title") });

      for (const list of ["mine", "toJoin", "toWatch"] as const) {
        expect(within(panel(list)).getByText(t("loading"))).toBeTruthy();
      }
      expect(screen.getAllByText("–")).toHaveLength(3);
    });
  });

  describe("when its stream fails", () => {
    it("raises no toast and shows the reconnecting indicator after the delay", async () => {
      const s = setup();
      await s.load();
      await s.show({});
      await s.advance(0);
      s.lobby.fail(serverError(ErrorCode.INTERNAL));
      await s.advance(INDICATOR_DELAY_MS - 1);
      expect(screen.queryByRole("status")).toBeNull();
      await s.advance(1);
      expect(screen.getByRole("status").textContent).toContain(
        t("connection.reconnecting"),
      );
      expect(screen.queryByRole("alert")).toBeNull();
    });
  });

  describe("the page", () => {
    it("holds each panel's games in the order the server sent them", async () => {
      const s = setup();
      await s.load();
      await s.show({
        mine: [
          { id: 3n, name: "C", seats: [ME] },
          { id: 1n, name: "A", seats: [ME] },
          { id: 2n, name: "B", seats: [ME] },
        ],
        join: [
          { id: 9n, name: "Z" },
          { id: 5n, name: "E" },
        ],
        watch: [
          { id: 8n, name: "Y" },
          { id: 4n, name: "D" },
          { id: 6n, name: "F" },
        ],
      });
      expect(namesIn(panel("mine"))).toEqual(["C", "A", "B"]);
      expect(namesIn(panel("toJoin"))).toEqual(["Z", "E"]);
      expect(namesIn(panel("toWatch"))).toEqual(["Y", "D", "F"]);
    });

    it("shows each list's own message when it is empty, whatever is typed", async () => {
      const s = setup();
      await s.load();
      await s.show({});
      fireEvent.change(screen.getByRole("searchbox"), {
        target: { value: "nothing matches this" },
      });
      for (const list of ["mine", "toJoin", "toWatch"] as const) {
        const region = panel(list);
        expect(
          within(region).getByText(t(`lobby.lists.${list}.empty`)),
        ).toBeTruthy();
        expect(within(region).queryByText(t("loading"))).toBeNull();
      }
    });
  });

  describe("the hero", () => {
    /** The figure of a stat card: the card is the label's parent. */
    function figure(stat: "joinable" | "seats" | "inProgress"): string {
      const note = t(`lobby.stats.${stat}.description`);
      // "In progress" is also a card's badge: the stat card is the one
      // that holds the description.
      const label = screen
        .getAllByText(t(`lobby.stats.${stat}.label`))
        .find((each) => each.parentElement?.textContent.includes(note));
      const card = label?.parentElement;
      if (!label || !card) throw new Error("no stat card");
      return card.textContent
        .slice(label.textContent.length)
        .slice(0, -note.length);
    }

    const LISTS: Lists = {
      mine: [
        { id: 1n, name: "M1", seats: [ME], started: true },
        { id: 2n, name: "M2", seats: [ME] },
      ],
      join: [{ id: 3n, name: "J1", seats: [human(2, "Kim")] }],
      watch: [{ id: 6n, name: "W1", seats: [human(2, "Kim")], started: true }],
      // More than are sent, as when the lists are cut short.
      gamesToJoinTotal: 341,
      gamesToWatchTotal: 250,
      freeSeatsTotal: 612,
    };

    it("shows the server's totals, with the started games of My games added to the games to watch, whatever the search", async () => {
      const s = setup();
      await s.load();
      await s.show(LISTS);
      fireEvent.change(screen.getByRole("searchbox"), {
        target: { value: "no game is called this" },
      });
      expect(figure("joinable")).toBe("341");
      expect(figure("seats")).toBe("612");
      expect(figure("inProgress")).toBe("251");
    });
  });
});

describe("a card", () => {
  const TABLE: Entry = {
    id: 12n,
    name: "Friday Night",
    seats: [human(2, "Kim"), ai(), FREE, ME],
    host: 2,
    ago: 5 * MINUTE,
  };

  async function showOne(e: Entry, list: "mine" | "join" | "watch" = "watch") {
    const s = setup();
    await s.load();
    await s.show({ [list]: [e] });
    return s;
  }

  it("shows its number, badge, host, counts, age and seats", async () => {
    await showOne({
      ...TABLE,
      seats: [
        ME,
        ai(undefined, { displayName: "Marvin" }),
        FREE,
        ai("Lee", { displayName: "Marvin" }),
      ],
      host: 1,
    });
    const card = article("Friday Night");
    expect(
      within(card).getByRole("heading", { name: "Friday Night" }),
    ).toBeTruthy();
    expect(
      within(card).getByText(t("lobby.card.game", { id: "12" })),
    ).toBeTruthy();
    expect(within(card).getByText(t("lobby.card.notStarted"))).toBeTruthy();
    expect(tile(card, t("lobby.card.host"))).toBe(`Ada${t("table.you")}`);
    expect(tile(card, t("lobby.card.players"))).toBe(
      t("lobby.card.playerCount", { n: 3 }),
    );
    expect(tile(card, t("lobby.card.seatsOpen"))).toBe("1");
    const age = within(card).getByText(t("lobby.time.minutes", { n: 5 }));
    expect(age.getAttribute("datetime")).toBe(
      new Date(FAKE_CLOCK_START_MS - 5 * MINUTE).toISOString(),
    );
    expect(
      within(card)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual([
      `Ada${t("table.you")}`,
      `Marvin${t("table.ai")}`,
      t("lobby.card.freeSeat"),
      `${t("table.repeated", { name: "Marvin", count: 2 })}${t("table.ai")}`,
    ]);
  });

  it("shows its age again within a minute of a change, with no message from the server", async () => {
    const s = await showOne({ ...TABLE, ago: 30_000 });
    const age = () => tile(article("Friday Night"), t("lobby.card.created"));
    expect(age()).toBe(t("lobby.time.justNow"));

    // The words change when 30 s more have passed; a minute after that
    // they are right.
    await s.advance(30_000 + MINUTE);
    expect(age()).toBe(t("lobby.time.minutes", { n: 1 }));
  });

  describe("Your turn", () => {
    const MINE: Entry = { id: 7n, name: "Mine", seats: [ME], host: 9 };

    it("comes and goes on the card the user stream's list names, with no message on the lobby's stream", async () => {
      const s = setup();
      await s.load([]);
      await s.show({
        mine: [MINE, { id: 8n, name: "Other", seats: [ME], host: 9 }],
      });
      const label = () =>
        within(article("Mine")).queryByText(t("lobby.card.yourTurn"));
      expect(label()).toBeNull();

      await act(async () => {
        s.users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [7n], token: "w2" },
          },
        });
        await settle();
      });
      expect(label()).toBeTruthy();
      expect(
        within(article("Other")).queryByText(t("lobby.card.yourTurn")),
      ).toBeNull();

      await act(async () => {
        s.users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [], token: "w3" },
          },
        });
        await settle();
      });
      expect(label()).toBeNull();
    });
  });

  describe("its controls", () => {
    const SEATED: Entry = { id: 7n, name: "Table", seats: [ME], host: 9 };
    const AWAY: Entry = {
      id: 7n,
      name: "Table",
      seats: [human(9, "Kim"), ai("Ada")],
      host: 9,
    };

    const buttons = (card: HTMLElement) =>
      within(card)
        .queryAllByRole("button")
        .map((each) => each.textContent);
    const links = (card: HTMLElement) =>
      within(card)
        .queryAllByRole("link")
        .map((each) => each.textContent);

    it("are the link Go to game in My games for a person with a seat", async () => {
      const s = await showOne(SEATED, "mine");
      const card = article("Table");
      expect(links(card)).toEqual([t("lobby.actions.goToGame")]);
      expect(buttons(card)).toEqual([]);

      fireEvent.click(within(card).getByRole("link"));
      await s.advance(0);
      expect(s.history.location.pathname).toBe("/games/7");
    });

    it("are Rejoin and Delete in My games for a host with no seat", async () => {
      await showOne({ ...AWAY, host: 1 }, "mine");
      const card = article("Table");
      expect(buttons(card)).toEqual([
        t("lobby.actions.rejoin"),
        t("lobby.actions.delete"),
      ]);
      expect(links(card)).toEqual([]);
    });

    it("are Join, with a note, and Watch in Games to join when the seat is an AI player's", async () => {
      await showOne(
        {
          id: 7n,
          name: "Table",
          seats: [human(9, "Kim"), ai(), ai(), ai()],
          join: JoinOption.AI_SEAT,
        },
        "join",
      );
      const card = article("Table");
      expect(buttons(card)).toEqual([t("lobby.actions.join")]);
      expect(within(card).getByText(t("lobby.card.aiSeat"))).toBeTruthy();
      expect(links(card)).toEqual([t("lobby.actions.watch")]);
    });

    it("are the link Watch alone in Games to watch", async () => {
      await showOne(
        { id: 7n, name: "Table", seats: [human(9, "Kim")], started: true },
        "watch",
      );
      const card = article("Table");
      expect(links(card)).toEqual([t("lobby.actions.watch")]);
      expect(buttons(card)).toEqual([]);
      expect(within(card).queryByText(t("lobby.card.aiSeat"))).toBeNull();
    });
  });
});

describe("the search", () => {
  const LISTS: Lists = {
    mine: [
      { id: 101n, name: "Friday Night", seats: [ME], host: 1 },
      { id: 102n, name: "Chess Club", seats: [ME, human(2, "Kim Park")] },
    ],
    join: [
      { id: 203n, name: "Open Table", seats: [human(3, "Lee Moss")] },
      { id: 204n, name: "Friday Lunch", seats: [human(4, "Sam")] },
    ],
    watch: [
      {
        id: 305n,
        name: "Late One",
        seats: [human(5, "Joe"), ai("Kim Park")],
        started: true,
      },
    ],
  };

  const search = () => screen.getByRole<HTMLInputElement>("searchbox");
  const type = (query: string) => {
    fireEvent.change(search(), { target: { value: query } });
  };
  const shown = () => ({
    mine: namesIn(panel("mine")),
    toJoin: namesIn(panel("toJoin")),
    toWatch: namesIn(panel("toWatch")),
  });

  async function start(lists: Lists = LISTS) {
    const s = setup();
    await s.load();
    await s.show(lists);
    return s;
  }

  describe("the box", () => {
    it("is the same box when the lists arrive, and what was typed before is applied to them", async () => {
      const s = setup();
      await s.load();
      await screen.findByRole("searchbox");
      const box = search();
      type("chess");

      await s.show(LISTS);
      expect(search()).toBe(box);
      expect(box.value).toBe("chess");
      expect(shown()).toEqual({
        mine: ["Chess Club"],
        toJoin: [],
        toWatch: [],
      });
    });
  });

  it("shows only the games that match, in their order", async () => {
    await start();
    type("friday");
    expect(shown()).toEqual({
      mine: ["Friday Night"],
      toJoin: ["Friday Lunch"],
      toWatch: [],
    });
  });

  describe("a list", () => {
    it("that holds games, none of which match, says No games match your search", async () => {
      await start();
      type("chess");
      expect(
        within(panel("toJoin")).getByText(t("lobby.search.noMatches")),
      ).toBeTruthy();
      expect(
        within(panel("toWatch")).getByText(t("lobby.search.noMatches")),
      ).toBeTruthy();
      expect(
        within(panel("mine")).queryByText(t("lobby.search.noMatches")),
      ).toBeNull();
    });
  });
});
