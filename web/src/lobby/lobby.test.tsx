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
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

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

  it.each([["/games/7"], ["/no/such/page"]])(
    "opens no stream at %s",
    async (path) => {
      const s = setup({ path });
      await s.load();
      await s.advance(60_000);
      expect(s.lobby.requests).toHaveLength(0);
      expect(s.calls("WatchLobby")).toHaveLength(0);
    },
  );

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
    it("has, in order, the hero, the search box and the panels My games, Games to join, Games to watch and Recently finished", async () => {
      const s = setup();
      await s.load();
      await s.show({
        mine: [{ id: 1n, name: "Mine", seats: [ME] }],
        join: [{ id: 2n, name: "Joinable" }],
        watch: [{ id: 3n, name: "Watchable" }],
      });

      const title = screen.getByRole("heading", {
        name: t("lobby.hero.title"),
      });
      const search = screen.getByRole("searchbox");
      const panels = screen.getAllByRole("heading", { level: 2 });
      expect(panels.map((each) => each.textContent)).toEqual([
        t("lobby.lists.mine.title"),
        t("lobby.lists.toJoin.title"),
        t("lobby.lists.toWatch.title"),
        t("lobby.lists.finished.title"),
      ]);
      const before = (a: Node, b: Node) =>
        Boolean(
          a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING,
        );
      expect(before(title, search)).toBe(true);
      expect(before(search, panels[0] as Node)).toBe(true);
    });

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

    it.each(["mine", "toJoin", "toWatch"] as const)(
      "shows the message of an empty %s list in place of cards",
      async (list) => {
        const s = setup();
        await s.load();
        await s.show({});
        const region = panel(list);
        expect(
          within(region).getByText(t(`lobby.lists.${list}.empty`)),
        ).toBeTruthy();
        expect(within(region).queryAllByRole("article")).toHaveLength(0);
        expect(within(region).queryByText(t("loading"))).toBeNull();
      },
    );
  });

  describe("the hero", () => {
    it("shows the kicker, title, description, the three stat cards and Create game, and no Refresh", async () => {
      const s = setup();
      await s.load();
      await s.show({});

      expect(screen.getByText(t("lobby.hero.kicker"))).toBeTruthy();
      expect(
        screen.getByRole("heading", { name: t("lobby.hero.title") }),
      ).toBeTruthy();
      expect(screen.getByText(t("lobby.hero.description"))).toBeTruthy();
      expect(
        screen.getByRole("button", { name: t("lobby.create") }),
      ).toBeTruthy();
      expect(screen.queryByRole("button", { name: /refresh/i })).toBeNull();
      for (const stat of ["joinable", "seats", "inProgress"] as const) {
        expect(screen.getByText(t(`lobby.stats.${stat}.label`))).toBeTruthy();
        expect(
          screen.getByText(t(`lobby.stats.${stat}.description`)),
        ).toBeTruthy();
      }
    });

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
      join: [
        // Three free seats.
        { id: 3n, name: "J1", seats: [human(2, "Kim")] },
        // Two free seats: an AI player's seat is not free.
        { id: 4n, name: "J2", seats: [human(2, "Kim"), ai()] },
        // No free seat, joinable by taking an AI player's.
        {
          id: 5n,
          name: "J3",
          seats: [human(2, "Kim"), ai(), ai(), ai()],
          join: JoinOption.AI_SEAT,
        },
      ],
      watch: [
        { id: 6n, name: "W1", seats: [human(2, "Kim")], started: true },
        { id: 7n, name: "W2", seats: [human(2, "Kim")], started: true },
        { id: 8n, name: "W3", seats: [human(2, "Kim")] },
      ],
      // More than are sent, as when the lists are cut short.
      gamesToJoinTotal: 341,
      gamesToWatchTotal: 250,
      freeSeatsTotal: 612,
    };

    it("shows the server's totals, with the started games of My games added to the games to watch", async () => {
      const s = setup();
      await s.load();
      await s.show(LISTS);
      expect(figure("joinable")).toBe("341");
      expect(figure("seats")).toBe("612");
      expect(figure("inProgress")).toBe("251");
    });

    it("counts every game, whatever the search", async () => {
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

    it("shows zeros for empty lists", async () => {
      const s = setup();
      await s.load();
      await s.show({});
      expect(figure("joinable")).toBe("0");
      expect(figure("seats")).toBe("0");
      expect(figure("inProgress")).toBe("0");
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

  describe("its heading", () => {
    it("is an article named by the game's name, which is its heading", async () => {
      await showOne(TABLE);
      const card = article("Friday Night");
      expect(
        within(card).getByRole("heading", { name: "Friday Night" }),
      ).toBeTruthy();
    });

    it("shows Game {id} above the heading, not as a heading, with the id as plain digits", async () => {
      await showOne({ ...TABLE, id: 1234567n });
      const card = article("Friday Night");
      const kicker = within(card).getByText(
        t("lobby.card.game", { id: "1234567" }),
      );
      const heading = within(card).getByRole("heading");
      expect(
        kicker.compareDocumentPosition(heading) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
      expect(
        within(card).queryByRole("heading", {
          name: t("lobby.card.game", { id: "1234567" }),
        }),
      ).toBeNull();
    });

    it.each([
      [false, "notStarted", "inProgress"],
      [true, "inProgress", "notStarted"],
    ] as const)(
      "shows a badge by the entry's started, %s",
      async (started, shown, hidden) => {
        await showOne({ ...TABLE, started });
        const card = article("Friday Night");
        expect(within(card).getByText(t(`lobby.card.${shown}`))).toBeTruthy();
        expect(within(card).queryByText(t(`lobby.card.${hidden}`))).toBeNull();
      },
    );
  });

  describe("its tiles", () => {
    it("come in the order Players, Seats open, Host, Created", async () => {
      await showOne(TABLE);
      const card = article("Friday Night");
      const labels = [
        t("lobby.card.players"),
        t("lobby.card.seatsOpen"),
        t("lobby.card.host"),
        t("lobby.card.created"),
      ].map((label) => within(card).getByText(label));
      for (let i = 1; i < labels.length; i++) {
        expect(
          (labels[i - 1] as Node).compareDocumentPosition(labels[i] as Node) &
            Node.DOCUMENT_POSITION_FOLLOWING,
        ).toBeTruthy();
      }
    });

    it.each([
      [[], 0],
      [[human(2, "Kim")], 1],
      [[human(2, "Kim"), ai()], 2],
      [[human(2, "Kim"), FREE, ai("Lee"), human(4, "Sam")], 3],
      [[human(2, "Kim"), ai(), ai(), ai()], 4],
    ] as const)(
      "show the players as the seats that hold a person or an AI player, and the seats open as the rest",
      async (seats, n) => {
        await showOne({ ...TABLE, seats });
        const card = article("Friday Night");
        expect(tile(card, t("lobby.card.players"))).toBe(
          t("lobby.card.playerCount", { n }),
        );
        expect(tile(card, t("lobby.card.seatsOpen"))).toBe(String(4 - n));
      },
    );

    it("shows the host as the display name of the seat whose person has the host's id", async () => {
      await showOne({
        ...TABLE,
        seats: [human(2, "Kim"), human(3, "Lee"), FREE, FREE],
        host: 3,
      });
      expect(tile(article("Friday Night"), t("lobby.card.host"))).toBe("Lee");
    });

    it("marks the host with you when the host is the person", async () => {
      await showOne({
        ...TABLE,
        seats: [human(2, "Kim"), ME, FREE, FREE],
        host: 1,
      });
      expect(tile(article("Friday Night"), t("lobby.card.host"))).toBe(
        `Ada${t("table.you")}`,
      );
    });

    it("shows a dash as the host when no seat holds the host's id", async () => {
      await showOne({ ...TABLE, seats: [human(2, "Kim")], host: 77 });
      expect(tile(article("Friday Night"), t("lobby.card.host"))).toBe("–");
    });

    it.each([
      [0, "justNow", 0],
      [30_000, "justNow", 0],
      [MINUTE - 1, "justNow", 0],
      [-10 * MINUTE, "justNow", 0],
      [-3 * DAY, "justNow", 0],
      [MINUTE, "minutes", 1],
      [MINUTE + 59_999, "minutes", 1],
      [5 * MINUTE, "minutes", 5],
      [59 * MINUTE, "minutes", 59],
      [HOUR - 1, "minutes", 59],
      [HOUR, "hours", 1],
      [HOUR + 59 * MINUTE, "hours", 1],
      [23 * HOUR, "hours", 23],
      [DAY - 1, "hours", 23],
      [DAY, "days", 1],
      [DAY + 23 * HOUR, "days", 1],
      [3 * DAY + 5 * HOUR, "days", 3],
    ] as const)(
      "shows a game created %i ms ago as %s %s",
      async (ago, unit, n) => {
        await showOne({ ...TABLE, ago });
        const words =
          unit === "justNow"
            ? t("lobby.time.justNow")
            : t(`lobby.time.${unit}`, { n });
        expect(tile(article("Friday Night"), t("lobby.card.created"))).toBe(
          words,
        );
      },
    );

    it("shows the created time as a time element holding the instant in ISO 8601", async () => {
      await showOne({ ...TABLE, ago: 5 * MINUTE });
      const card = article("Friday Night");
      const time = within(card).getByText(t("lobby.time.minutes", { n: 5 }));
      expect(time.tagName).toBe("TIME");
      expect(time.getAttribute("datetime")).toBe(
        new Date(FAKE_CLOCK_START_MS - 5 * MINUTE).toISOString(),
      );
    });

    it("shows the created time again, with no message from the server, within a minute of the clock passing a change", async () => {
      const s = await showOne({ ...TABLE, ago: 30_000 });
      const card = () => article("Friday Night");
      expect(tile(card(), t("lobby.card.created"))).toBe(
        t("lobby.time.justNow"),
      );

      // The words change when 30 s more have passed; a minute after that
      // they are right.
      await s.advance(30_000 + MINUTE);
      expect(tile(card(), t("lobby.card.created"))).toBe(
        t("lobby.time.minutes", { n: 1 }),
      );
    });

    it("shows the created time again across a change of unit", async () => {
      const s = await showOne({ ...TABLE, ago: DAY - 30_000 });
      const card = () => article("Friday Night");
      expect(tile(card(), t("lobby.card.created"))).toBe(
        t("lobby.time.hours", { n: 23 }),
      );
      await s.advance(30_000 + MINUTE);
      expect(tile(card(), t("lobby.card.created"))).toBe(
        t("lobby.time.days", { n: 1 }),
      );
    });

    it("keeps the time element's instant when the words change", async () => {
      const s = await showOne({ ...TABLE, ago: 30_000 });
      await s.advance(HOUR + MINUTE);
      const time = within(article("Friday Night")).getByText(
        t("lobby.time.hours", { n: 1 }),
      );
      expect(time.getAttribute("datetime")).toBe(
        new Date(FAKE_CLOCK_START_MS - 30_000).toISOString(),
      );
    });
  });

  describe("its seats", () => {
    function seatItems(card: HTMLElement) {
      return within(card).getAllByRole("listitem");
    }

    it("are listed in seat order, a person by display name with you on the person's own, and an AI player, a stand-in too, by the name drawn for its seat, marked AI", async () => {
      await showOne({
        ...TABLE,
        seats: [
          ME,
          ai(undefined, { displayName: "Marvin" }),
          human(3, "Kim"),
          ai("Lee", { displayName: "Orac" }),
        ],
      });
      const texts = seatItems(article("Friday Night")).map(
        (item) => item.textContent,
      );
      expect(texts).toEqual([
        `Ada${t("table.you")}`,
        `Marvin${t("table.ai")}`,
        "Kim",
        `Orac${t("table.ai")}`,
      ]);
    });

    it("name the AI players of one name as the table does, numbering the repeats in seat order", async () => {
      await showOne({
        ...TABLE,
        seats: [ai(), ai(), ai(), ai()].map((_, index) =>
          ai(undefined, { displayName: index === 3 ? "Zen" : "HAL" }),
        ),
      });
      const texts = seatItems(article("Friday Night")).map(
        (item) => item.textContent,
      );
      expect(texts).toEqual([
        `HAL${t("table.ai")}`,
        `${t("table.repeated", { name: "HAL", count: 2 })}${t("table.ai")}`,
        `${t("table.repeated", { name: "HAL", count: 3 })}${t("table.ai")}`,
        `Zen${t("table.ai")}`,
      ]);
    });

    it("read Free seat for a free seat", async () => {
      await showOne({ ...TABLE, seats: [human(2, "Kim"), FREE, FREE, FREE] });
      const texts = seatItems(article("Friday Night")).map(
        (item) => item.textContent,
      );
      expect(texts).toEqual([
        "Kim",
        t("lobby.card.freeSeat"),
        t("lobby.card.freeSeat"),
        t("lobby.card.freeSeat"),
      ]);
    });

    it("number a repeated name", async () => {
      await showOne({
        ...TABLE,
        seats: [human(2, "Kim"), human(3, "Kim"), FREE, FREE],
      });
      const texts = seatItems(article("Friday Night")).map(
        (item) => item.textContent,
      );
      expect(texts.slice(0, 2)).toEqual([
        t("table.repeated", { name: "Kim", count: 1 }),
        t("table.repeated", { name: "Kim", count: 2 }),
      ]);
    });

    it("are four, whoever sits", async () => {
      await showOne({ ...TABLE, seats: [] });
      expect(seatItems(article("Friday Night"))).toHaveLength(4);
    });
  });

  describe("Your turn", () => {
    const MINE: Entry = { id: 7n, name: "Mine", seats: [ME], host: 9 };

    it("shows on a card of My games whose id is in the user stream's list, and on no other", async () => {
      const s = setup();
      await s.load([7n]);
      await s.show({
        mine: [MINE, { id: 8n, name: "Other", seats: [ME], host: 9 }],
      });
      expect(
        within(article("Mine")).queryByText(t("lobby.card.yourTurn")),
      ).toBeTruthy();
      expect(
        within(article("Other")).queryByText(t("lobby.card.yourTurn")),
      ).toBeNull();
    });

    it("comes and goes as the user stream's list changes, with no message on the lobby's stream", async () => {
      const s = setup();
      await s.load([]);
      await s.show({ mine: [MINE] });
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

    it("shows on no card while the user stream has sent no list", async () => {
      const s = setup();
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await s.show({ mine: [MINE] });
      expect(
        within(article("Mine")).queryByText(t("lobby.card.yourTurn")),
      ).toBeNull();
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
      await showOne(SEATED, "mine");
      const card = article("Table");
      expect(links(card)).toEqual([t("lobby.actions.goToGame")]);
      expect(buttons(card)).toEqual([]);
      expect(
        within(card)
          .getByRole("link", { name: t("lobby.actions.goToGame") })
          .getAttribute("href"),
      ).toBe("/games/7");
    });

    it("are the button Rejoin in My games for a person with no seat", async () => {
      await showOne(AWAY, "mine");
      const card = article("Table");
      expect(buttons(card)).toEqual([t("lobby.actions.rejoin")]);
      expect(links(card)).toEqual([]);
    });

    it.each([
      ["with a seat", SEATED, "link"],
      ["with no seat", AWAY, "button"],
    ] as const)(
      "add Delete to the host in My games, %s",
      async (_who, base, kind) => {
        await showOne({ ...base, host: 1 }, "mine");
        const card = article("Table");
        expect(buttons(card)).toContain(t("lobby.actions.delete"));
        const entering =
          kind === "link"
            ? links(card)
            : buttons(card).filter((b) => b !== t("lobby.actions.delete"));
        expect(entering).toEqual([
          kind === "link"
            ? t("lobby.actions.goToGame")
            : t("lobby.actions.rejoin"),
        ]);
      },
    );

    it("give no Delete to a person who is not the host", async () => {
      await showOne(SEATED, "mine");
      expect(
        within(article("Table")).queryByRole("button", {
          name: t("lobby.actions.delete"),
        }),
      ).toBeNull();
    });

    it("are Join and Watch in Games to join for a free seat, with no note", async () => {
      await showOne(
        {
          id: 7n,
          name: "Table",
          seats: [human(9, "Kim")],
          join: JoinOption.FREE_SEAT,
        },
        "join",
      );
      const card = article("Table");
      expect(buttons(card)).toEqual([t("lobby.actions.join")]);
      expect(links(card)).toEqual([t("lobby.actions.watch")]);
      expect(
        within(card)
          .getByRole("link", { name: t("lobby.actions.watch") })
          .getAttribute("href"),
      ).toBe("/games/7");
      expect(within(card).queryByText(t("lobby.card.aiSeat"))).toBeNull();
    });

    it("add the note to Join in Games to join when the seat is an AI player's", async () => {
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

    it.each([
      ["Go to game", SEATED, "mine", "goToGame"],
      ["Watch", { ...SEATED, seats: [human(9, "Kim")] }, "join", "watch"],
      ["Watch", { ...SEATED, seats: [human(9, "Kim")] }, "watch", "watch"],
    ] as const)(
      "make the link %s go to the game and call nothing",
      async (_name, base, list, key) => {
        const s = await showOne(base, list);
        fireEvent.click(
          within(article("Table")).getByRole("link", {
            name: t(`lobby.actions.${key}`),
          }),
        );
        await s.advance(0);
        expect(s.history.location.pathname).toBe("/games/7");
        for (const method of [
          "JoinGame",
          "TakeAISeat",
          "TakeSeatBack",
          "DeleteGame",
          "CreateGame",
        ]) {
          expect(s.calls(method)).toHaveLength(0);
        }
      },
    );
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
    it("is there before the first lists, named Search games, with its placeholder", async () => {
      const s = setup();
      await s.load();
      const box = await screen.findByRole("searchbox", {
        name: t("lobby.search.label"),
      });
      expect(box.getAttribute("placeholder")).toBe(
        t("lobby.search.placeholder"),
      );
    });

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

    it("stays with no games at all, where each panel keeps its own empty message whatever is typed", async () => {
      const s = setup();
      await s.load();
      await screen.findByRole("searchbox");
      const box = search();

      await s.show({});
      expect(search()).toBe(box);
      type("nothing matches this");
      for (const list of ["mine", "toJoin", "toWatch", "finished"] as const) {
        const region = screen.getByRole("region", {
          name: t(`lobby.lists.${list}.title`),
        });
        expect(
          within(region).getByText(t(`lobby.lists.${list}.empty`)),
        ).toBeTruthy();
        expect(
          within(region).queryByText(t("lobby.search.noMatches")),
        ).toBeNull();
      }
    });
  });

  describe("a query", () => {
    it.each([
      [
        "a game's name",
        "chess",
        { mine: ["Chess Club"], toJoin: [], toWatch: [] },
      ],
      [
        "a game's name, in the lists' order",
        "friday",
        { mine: ["Friday Night"], toJoin: ["Friday Lunch"], toWatch: [] },
      ],
      ["a game's id", "203", { mine: [], toJoin: ["Open Table"], toWatch: [] }],
      ["part of an id", "30", { mine: [], toJoin: [], toWatch: ["Late One"] }],
      [
        "a person's display name",
        "lee moss",
        { mine: [], toJoin: ["Open Table"], toWatch: [] },
      ],
      [
        "the name of the person an AI player plays for, and of one seated",
        "kim park",
        { mine: ["Chess Club"], toJoin: [], toWatch: ["Late One"] },
      ],
      [
        "a part of a name, in another case",
        "PARK",
        { mine: ["Chess Club"], toJoin: [], toWatch: ["Late One"] },
      ],
    ])(
      "matching %s shows only the games that match",
      async (_what, query, expected) => {
        await start();
        type(query);
        expect(shown()).toEqual(expected);
      },
    );

    it("is trimmed", async () => {
      await start();
      type("   chess  ");
      expect(shown()).toEqual({
        mine: ["Chess Club"],
        toJoin: [],
        toWatch: [],
      });
    });

    it.each([[""], ["   "]])(
      "that is blank, %j, shows every game",
      async (query) => {
        await start();
        type("zzz");
        type(query);
        expect(shown()).toEqual({
          mine: ["Friday Night", "Chess Club"],
          toJoin: ["Open Table", "Friday Lunch"],
          toWatch: ["Late One"],
        });
      },
    );

    it("keeps the games in their order", async () => {
      await start({
        join: [
          { id: 5n, name: "Delta table" },
          { id: 2n, name: "Alpha table" },
          { id: 9n, name: "Charlie table" },
        ],
      });
      type("table");
      expect(shown().toJoin).toEqual([
        "Delta table",
        "Alpha table",
        "Charlie table",
      ]);
    });
  });

  it("does not match the name drawn for an AI player's seat", async () => {
    await start({
      watch: [
        {
          id: 1n,
          name: "Plain",
          seats: [ai(undefined, { displayName: "Marvin" })],
        },
      ],
    });
    type("marvin");
    expect(shown().toWatch).toEqual([]);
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

    it("that holds no games shows its own empty message, query or not", async () => {
      await start({ join: [{ id: 1n, name: "Alpha" }] });
      expect(
        within(panel("mine")).getByText(t("lobby.lists.mine.empty")),
      ).toBeTruthy();

      type("nothing matches this");
      expect(
        within(panel("mine")).getByText(t("lobby.lists.mine.empty")),
      ).toBeTruthy();
      expect(
        within(panel("mine")).queryByText(t("lobby.search.noMatches")),
      ).toBeNull();
      expect(
        within(panel("toWatch")).getByText(t("lobby.lists.toWatch.empty")),
      ).toBeTruthy();
      expect(
        within(panel("toJoin")).getByText(t("lobby.search.noMatches")),
      ).toBeTruthy();
    });
  });
});
