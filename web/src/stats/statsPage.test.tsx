// @vitest-environment jsdom
import type { ConnectError } from "@connectrpc/connect";
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type { GetStatsResponse } from "../gen/nommie/v1/stats_pb";
import { INDICATOR_DELAY_MS } from "../live/timings";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";
import {
  compared,
  noStats,
  place,
  someStats,
  sparseStats,
} from "../test/stats";

function setup(
  handler: () => GetStatsResponse | Promise<GetStatsResponse>,
  options: {
    userId?: bigint;
  } = {},
) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({
        user: aUser({ id: options.userId ?? 1n, displayName: "Ada" }),
      }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    stats: { getStats: () => Promise.resolve(handler()) },
  });
  const app = renderApp({
    server,
    path: "/stats",
  });
  const flush = () =>
    act(async () => {
      await settle();
    });
  return {
    ...app,
    server,
    flush,
    async load() {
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
            value: { gameIds: [], token: "w" },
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
    requests: () =>
      server.received.filter((call) => call.procedure.endsWith("/GetStats")),
  };
}

/** The page, open and answered. */
async function open(
  stats: GetStatsResponse,
  options: Parameters<typeof setup>[1] = {},
) {
  const s = setup(() => stats, options);
  await s.load();
  await s.flush();
  return s;
}

/** An element's text with no white space, so that spacing is not asserted. */
const squash = (text: string | null | undefined) =>
  (text ?? "").replace(/\s/g, "");

const main = () => screen.getByRole("main");

const percent = (value: number) => squash(t("stats.percent", { value }));
const counted = (value: number, count: number) =>
  percent(value) + squash(t("stats.of", { count }));
const notEnough = squash(t("stats.notEnough"));

/** The label's text and whatever stands beside it. */
function beside(label: string): string {
  const element = within(main()).getByText(label);
  return squash(element.parentElement?.textContent);
}

/** The share over all bids: the label that has both parts beside it. */
function bidsMadeTile(): string {
  const labels = within(main())
    .getAllByText(t("stats.play.bidsMade"))
    .filter(
      (label) =>
        !label.closest("table") &&
        label.parentElement?.textContent.includes(t("stats.everyoneElse")),
    );
  expect(labels).toHaveLength(1);
  const text = squash(labels[0]?.parentElement?.textContent);
  // A symbol before the label says nothing, so it is left out.
  return text.slice(text.indexOf(squash(t("stats.play.bidsMade"))));
}

const bidsMadeText = (others: string, you: string) =>
  squash(t("stats.play.bidsMade")) +
  squash(t("stats.everyoneElse")) +
  others +
  squash(t("stats.you")) +
  you;

/** The first table at or around a title. */
function tableTitled(title: string): HTMLElement {
  let node: HTMLElement | null = within(main()).getByText(title);
  while (node && !node.querySelector("table")) node = node.parentElement;
  const table = node?.querySelector("table");
  if (!table) throw new Error(`no table titled ${title}`);
  return table;
}

const rowHeads = (table: HTMLElement) =>
  within(table)
    .getAllByRole("rowheader")
    .map((head) => squash(head.textContent));

/** A row's two figures, found by the column headings. */
function figures(table: HTMLElement, row: string) {
  const columns = within(table).getAllByRole("columnheader");
  const at = (name: string) => {
    const index = columns.findIndex((head) => head.textContent === name);
    expect(index, name).toBeGreaterThan(0);
    return index;
  };
  const head = within(table)
    .getAllByRole("rowheader")
    .find((each) => squash(each.textContent).endsWith(squash(row)));
  const cells = [...(head?.closest("tr")?.children ?? [])];
  if (cells.length === 0) throw new Error(`no row ${row}`);
  return [
    squash(cells[at(t("stats.everyoneElse"))]?.textContent),
    squash(cells[at(t("stats.you"))]?.textContent),
  ];
}

const aiCards = () => within(main()).getAllByRole("listitem");

function aiCard(index: number): HTMLElement {
  const card = aiCards()[index];
  if (!card) throw new Error(`no AI card ${String(index)}`);
  return card;
}

const inCard = (card: HTMLElement, label: string) => {
  const found = within(card)
    .getAllByText(label)
    .find((element) => !element.closest("table"));
  return squash(found?.parentElement?.textContent);
};

const suit = (trump: "spades" | "hearts" | "clubs" | "diamonds" | "none") =>
  t("gameOver.trump", { trump });

const withBids = (
  part: (bid: number) => ReturnType<typeof compared>,
): { bid: number; made: ReturnType<typeof compared> }[] =>
  Array.from({ length: 14 }, (_, bid) => ({ bid, made: part(bid) }));

const RECORD_LABELS = [
  "stats.records.highestScore",
  "stats.records.longestRun",
  "stats.records.highestBid",
  "stats.records.biggestWin",
  "stats.records.biggestComeback",
] as const;

describe("the totals", () => {
  it("state games, rounds and tricks, each beside its label", async () => {
    await open(someStats({ games: 3, rounds: 78, tricks: 552 }));
    expect(beside(t("stats.totals.games.label"))).toContain("3");
    expect(beside(t("stats.totals.rounds.label"))).toContain("78");
    expect(beside(t("stats.totals.tricks.label"))).toContain("552");
  });
});

describe("the compared figures", () => {
  it("shows the share over all bids beside its label, the viewer's after with its count", async () => {
    await open(someStats({ bidsMade: compared([2700, 5000], [89, 156]) }));
    // 54% and 57.05%.
    expect(bidsMadeTile()).toBe(bidsMadeText(percent(54), counted(57, 156)));
  });

  it("has a row for each bid below 7 and one for the rest", async () => {
    await open(
      someStats({ byBid: withBids(() => compared([1, 10], [2, 10])) }),
    );
    const table = tableTitled(t("stats.play.byBid"));
    expect(rowHeads(table)).toHaveLength(8);
    expect(figures(table, "6")).toEqual([percent(10), counted(20, 10)]);
    expect(figures(table, t("stats.play.orMore", { bid: 7 }))).toEqual([
      percent(10),
      counted(20, 70),
    ]);
  });

  it("has a row for each hand size from 2 to 13", async () => {
    await open(someStats());
    const table = tableTitled(t("stats.play.byHandSize"));
    expect(rowHeads(table)).toEqual(
      Array.from({ length: 12 }, (_, index) => String(index + 2)),
    );
    // The fixture's 13 cards: 33 of 100, and 3 of 12.
    expect(figures(table, "13")).toEqual([percent(33), counted(25, 12)]);
  });

  it("shows each trump's share of the choices and how often the chooser made the bid", async () => {
    await open(someStats());
    expect(
      figures(tableTitled(t("stats.play.trumpsChosen")), suit("spades")),
    ).toEqual([percent(31), counted(19, 42)]);
    expect(
      figures(tableTitled(t("stats.play.madeAfterChoosing")), suit("hearts")),
    ).toEqual([percent(50), counted(50, 8)]);
  });
});

it("shows the average winning score and how often the halfway leader won", async () => {
  await open(
    someStats({
      winningScore: { total: 1000n, count: 5 },
      halfwayLeader: { count: 2, of: 5 },
    }),
  );
  expect(beside(t("stats.play.winningScore"))).toContain("200");
  expect(beside(t("stats.play.halfway"))).toContain(percent(40));
});

describe("the limit of 5", () => {
  const four = compared([2, 4], [3, 5]);
  const five = compared([2, 5], [3, 4]);
  // Four instances for one part, five for the other, and each way round.
  const othersShort = [notEnough, counted(60, 5)];
  const youShort = [percent(40), notEnough];

  it("is applied to each part of the share over all bids", async () => {
    await open(someStats({ bidsMade: four }));
    expect(bidsMadeTile()).toBe(bidsMadeText(notEnough, counted(60, 5)));
  });

  it("is applied to each part of the dealer's and other seats' shares", async () => {
    await open(someStats({ dealer: four, notDealer: five }));
    const table = tableTitled(t("stats.play.biddingLast"));
    expect(figures(table, t("stats.play.dealer"))).toEqual(othersShort);
    expect(figures(table, t("stats.play.otherSeats"))).toEqual(youShort);
  });
});

describe("the records", () => {
  const ENDED = new Date(Date.UTC(2026, 11, 14, 20, 0));

  it("shows each with its value, holder and date beside its label", async () => {
    await open(someStats());
    const expected = [
      ["highestScore", t("stats.records.points", { value: 241 }), "Kim"],
      ["highestBid", "9", "Alex"],
      ["biggestWin", t("stats.records.points", { value: 74 }), "Kim"],
      ["biggestComeback", t("stats.records.points", { value: 48 }), "Alex"],
    ] as const;
    for (const [record, value, name] of expected) {
      const text = beside(t(`stats.records.${record}`));
      expect(text, record).toContain(squash(value));
      expect(text, record).toContain(name);
      expect(text, record).toContain(String(ENDED.getDate()));
      expect(text, record).toContain("2026");
      expect(text, record).not.toContain(t("stats.you"));
    }
  });

  it("tells the viewer by user id, not by name", async () => {
    await open(someStats(), { userId: 3n });
    expect(beside(t("stats.records.highestScore"))).toContain(t("stats.you"));
    expect(beside(t("stats.records.highestScore"))).not.toContain("Kim");
    expect(beside(t("stats.records.longestRun"))).toContain("Sam");
  });

  it("shows no record nobody holds", async () => {
    await open(sparseStats());
    expect(beside(t("stats.records.highestScore"))).toContain(t("stats.you"));
    for (const label of RECORD_LABELS.slice(1)) {
      expect(screen.queryByText(t(label)), label).toBeNull();
    }
  });
});

describe("the AI players", () => {
  it("lists each in the order sent, with version and share of the seats", async () => {
    await open(someStats());
    const expected = [
      ["Reckoner", "2.0", 60],
      ["Strategist", "1.3", 16],
      ["Tactician", "1.4", 12],
      ["Heuristic", "1.1", 8],
      ["Random", "1.0", 4],
    ] as const;
    expect(aiCards()).toHaveLength(expected.length);
    expected.forEach(([name, version, share], index) => {
      const card = aiCard(index);
      expect(card.textContent).toContain(name);
      expect(card.textContent).toContain(version);
      expect(squash(card.textContent)).toContain(percent(share));
    });
  });

  it("shows score, wins, bids made and how often people beat it", async () => {
    await open(someStats());
    const card = aiCard(0);
    // 45 of 180, 2520 of 4680, 180 of 540 and 2 of 6.
    expect(inCard(card, t("stats.ai.score"))).toBe(
      squash(t("stats.ai.score")) + "197",
    );
    expect(inCard(card, t("stats.ai.won"))).toBe(
      squash(t("stats.ai.won")) + percent(25),
    );
    expect(inCard(card, t("stats.ai.bidsMade"))).toBe(
      squash(t("stats.ai.bidsMade")) + percent(54),
    );
    expect(figures(card, t("stats.ai.beaten"))).toEqual([
      percent(33),
      counted(33, 6),
    ]);
  });
});

describe("the characters", () => {
  it("shows each with its figure and holder, the viewer told by user id", async () => {
    await open(someStats());
    // 1610 of 4600, 270 of 1104, 52 of 260 and 21 of 50.
    const expected = [
      ["boldest", "bids", 35, "Kim"],
      ["mostCautious", "bids", 24, t("stats.you")],
      ["zeroSpecialist", "zeros", 20, "Alex"],
      ["trumpDevotee", "trump", 42, "Robin"],
    ] as const;
    for (const [character, share, value, holder] of expected) {
      const text = beside(t(`stats.characters.${character}`));
      expect(text, character).toContain(
        squash(t(`stats.characters.${share}`, { value })),
      );
      expect(text, character).toContain(squash(holder));
    }
    expect(beside(t("stats.characters.trumpDevotee"))).toContain(
      squash(suit("hearts")),
    );
    // The viewer is user 1, signed in as Ada: the holder's name is Sam.
    expect(beside(t("stats.characters.mostCautious"))).not.toContain("Sam");
  });

  it("says what they wait for while they are unset", async () => {
    await open(sparseStats());
    expect(within(main()).getByText(t("stats.characters.title"))).toBeTruthy();
    expect(
      within(main()).getByText(t("stats.characters.waiting", { games: 5 })),
    ).toBeTruthy();
  });
});

describe("the leaderboard", () => {
  it("has a row for each place in the order sent, the viewer's as theirs", async () => {
    await open(
      someStats({
        leaderboard: {
          gamesNeeded: 5,
          callerGames: 6,
          places: [
            place(1, 3n, "Kim", 4212, 25, 11),
            place(2, 5n, "Robin", 1200, 8, 2),
            place(2, 4n, "Alex", 1500, 10, 3),
            place(4, 6n, "Jo", 1772, 12, 3),
            place(7, 1n, "Sam", 811, 6, 1),
          ],
        },
      }),
    );
    const rows = within(tableTitled(t("stats.leaderboard.title")))
      .getAllByRole("row")
      .slice(1)
      .map((row) => [...row.children].map((cell) => squash(cell.textContent)));
    const row = (
      position: string,
      name: string,
      average: string,
      count: number,
      games: number,
    ) => [
      position,
      squash(name),
      average,
      squash(t("stats.leaderboard.wins", { count, games })),
    ];
    expect(rows).toEqual([
      row("1", "Kim", "168.5", 11, 25),
      row("2", "Robin", "150.0", 2, 8),
      row("2", "Alex", "150.0", 3, 10),
      row("4", "Jo", "147.7", 3, 12),
      row("7", t("stats.you"), "135.2", 1, 6),
    ]);
  });

  it("tells a viewer short of games how many more, after saying nobody is on it", async () => {
    // One game of the viewer's, of the 5 needed.
    await open(sparseStats());
    const empty = within(main()).getByText(
      t("stats.leaderboard.empty", { games: 5 }),
    );
    const more = within(main()).getByText(
      t("stats.leaderboard.more", { count: 4 }),
    );
    expect(
      empty.compareDocumentPosition(more) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    const section = within(main())
      .getByText(t("stats.leaderboard.title"))
      .closest("section");
    expect(section?.querySelector("table")).toBeNull();
  });
});

describe("with no finished game", () => {
  it("says so and shows no section", async () => {
    await open(noStats());
    expect(screen.getByText(t("stats.empty"))).toBeTruthy();
    for (const key of [
      "stats.play.title",
      "stats.records.title",
      "stats.ai.title",
      "stats.characters.title",
      "stats.leaderboard.title",
    ] as const) {
      expect(screen.queryByText(t(key)), key).toBeNull();
    }
    expect(within(main()).queryAllByRole("table")).toEqual([]);
    expect(within(main()).queryAllByRole("listitem")).toEqual([]);
    expect(within(main()).queryByText(t("stats.notEnough"))).toBeNull();
  });
});

describe("fetching", () => {
  const gamesShown = () => beside(t("stats.totals.games.label"));

  function failing() {
    const state: { failure: ConnectError | null } = {
      failure: serverError(ErrorCode.INTERNAL),
    };
    const s = setup(() => {
      if (state.failure) throw state.failure;
      return someStats({ games: 7 });
    });
    return {
      ...s,
      answer() {
        state.failure = null;
      },
    };
  }

  it("retries a failed call until answered, under the reconnecting indicator", async () => {
    const s = failing();
    await s.load();
    await s.flush();
    const first = s.requests().length;
    expect(first).toBeGreaterThan(0);
    await s.advance(INDICATOR_DELAY_MS);
    expect(screen.getByRole("status").textContent).toContain(
      t("connection.reconnecting"),
    );
    // Short of the time after which a silent user stream counts as lost.
    await s.advance(8_000);
    expect(s.requests().length).toBeGreaterThan(first);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText(t("stats.empty"))).toBeNull();

    s.answer();
    await s.advance(11_000);
    expect(gamesShown()).toContain("7");
    expect(screen.queryByRole("status")).toBeNull();
    const answered = s.requests().length;
    await s.advance(60_000);
    expect(s.requests()).toHaveLength(answered);
  });
});
