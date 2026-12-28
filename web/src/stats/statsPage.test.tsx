// @vitest-environment jsdom
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type { GetStatsResponse } from "../gen/nommie/v1/stats_pb";
import { LOCALES } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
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
import { compared, noStats, someStats, sparseStats } from "../test/stats";

type Translate = typeof t;

function setup(
  handler: () => GetStatsResponse | Promise<GetStatsResponse>,
  options: {
    path?: string;
    userId?: bigint;
    locale?: (typeof LOCALES)[number];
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
    path: options.path ?? "/stats",
    languages: [options.locale ?? "en-GB"],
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
      const translate = options.locale
        ? createTranslator({
            locale: options.locale,
            messages: MESSAGES[options.locale],
          })
        : t;
      await screen.findByRole("button", {
        name: translate("header.account.menu", { name: "Ada" }),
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
function figures(table: HTMLElement, row: string, translate: Translate = t) {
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
    squash(cells[at(translate("stats.everyoneElse"))]?.textContent),
    squash(cells[at(translate("stats.you"))]?.textContent),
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

  it("are shown after a single game, with no limit of 5", async () => {
    await open(sparseStats());
    expect(beside(t("stats.totals.games.label"))).toContain("1");
    expect(beside(t("stats.totals.rounds.label"))).toContain("26");
    expect(beside(t("stats.totals.tricks.label"))).toContain("184");
    expect(beside(t("stats.totals.games.label"))).not.toContain(notEnough);
  });
});

describe("the compared figures", () => {
  it("shows the share over all bids beside its label, the viewer's after with its count", async () => {
    await open(someStats({ bidsMade: compared([2700, 5000], [89, 156]) }));
    // 54% and 57.05%.
    expect(bidsMadeTile()).toBe(bidsMadeText(percent(54), counted(57, 156)));
  });

  it("has a bid table of 0 to 6 and 7 or more", async () => {
    await open(someStats());
    const table = tableTitled(t("stats.play.byBid"));
    expect(rowHeads(table)).toEqual([
      "0",
      "1",
      "2",
      "3",
      "4",
      "5",
      "6",
      squash(t("stats.play.orMore", { bid: 7 })),
    ]);
  });

  it("adds bids of 7 and more together before showing them", async () => {
    await open(
      someStats({
        byBid: withBids((bid) =>
          bid < 7
            ? compared([1, 10], [1, 10])
            : // Others: 7 of 14. The caller: 5 of 5, from bids 9 to 13.
              compared([1, 2], bid >= 9 ? [1, 1] : [0, 0]),
        ),
      }),
    );
    const table = tableTitled(t("stats.play.byBid"));
    expect(figures(table, t("stats.play.orMore", { bid: 7 }))).toEqual([
      percent(50),
      counted(100, 5),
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

  it("has a row for the dealer and one for the other seats", async () => {
    await open(someStats());
    const table = tableTitled(t("stats.play.biddingLast"));
    expect(rowHeads(table)).toHaveLength(2);
    expect(figures(table, t("stats.play.dealer"))).toEqual([
      percent(47),
      counted(49, 39),
    ]);
    expect(figures(table, t("stats.play.otherSeats"))).toEqual([
      percent(56),
      counted(60, 117),
    ]);
  });

  it.each(["trumpsChosen", "madeAfterChoosing"] as const)(
    "has a row for each suit and for no trumps in %s",
    async (key) => {
      await open(someStats());
      const table = tableTitled(t(`stats.play.${key}`));
      const heads = rowHeads(table);
      expect(heads).toHaveLength(5);
      for (const trump of [
        "spades",
        "hearts",
        "clubs",
        "diamonds",
        "none",
      ] as const) {
        expect(
          heads.filter((head) => head.endsWith(squash(suit(trump)))),
        ).toHaveLength(1);
      }
    },
  );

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

  it("is applied to the viewer's share over all bids, with no number", async () => {
    await open(someStats({ bidsMade: five }));
    expect(bidsMadeTile()).toBe(bidsMadeText(percent(40), notEnough));
  });

  it("is applied to each part of each row of the bid and hand size tables", async () => {
    await open(
      someStats({
        byBid: withBids((bid) => (bid === 0 ? four : five)),
        byHandSize: Array.from({ length: 12 }, (_, index) => ({
          cards: index + 2,
          made: index === 0 ? four : five,
        })),
      }),
    );
    const byBid = tableTitled(t("stats.play.byBid"));
    expect(figures(byBid, "0")).toEqual(othersShort);
    expect(figures(byBid, "1")).toEqual(youShort);
    const bySize = tableTitled(t("stats.play.byHandSize"));
    expect(figures(bySize, "2")).toEqual(othersShort);
    expect(figures(bySize, "3")).toEqual(youShort);
  });

  it("is applied to each part of the dealer's and other seats' shares", async () => {
    await open(someStats({ dealer: four, notDealer: five }));
    const table = tableTitled(t("stats.play.biddingLast"));
    expect(figures(table, t("stats.play.dealer"))).toEqual(othersShort);
    expect(figures(table, t("stats.play.otherSeats"))).toEqual(youShort);
  });

  it("counts all of a part's choices for a trump's share, not the choices of that trump", async () => {
    const base = someStats();
    await open(
      someStats({
        trumps: base.trumps.map(({ trump }) => ({
          trump,
          // Others made 5 choices, the viewer 4.
          chosen: compared([1, 5], [1, 4]),
          made: compared([1, 4], [1, 5]),
        })),
      }),
    );
    expect(
      figures(tableTitled(t("stats.play.trumpsChosen")), suit("clubs")),
    ).toEqual([percent(20), notEnough]);
    expect(
      figures(tableTitled(t("stats.play.madeAfterChoosing")), suit("clubs")),
    ).toEqual([notEnough, counted(20, 5)]);
  });

  it("shows 0% for none out of 5", async () => {
    await open(someStats({ dealer: compared([0, 5], [0, 5]) }));
    expect(
      figures(tableTitled(t("stats.play.biddingLast")), t("stats.play.dealer")),
    ).toEqual([percent(0), counted(0, 5)]);
  });

  it("shows the viewer's figures where everyone else has none", async () => {
    await open(sparseStats());
    // 14 of 26.
    expect(bidsMadeTile()).toBe(bidsMadeText(notEnough, counted(54, 26)));
    const table = tableTitled(t("stats.play.biddingLast"));
    expect(figures(table, t("stats.play.dealer"))).toEqual([
      notEnough,
      counted(50, 6),
    ]);
  });

  it("holds back the winning score and halfway figure from 4 games", async () => {
    await open(
      someStats({
        winningScore: { total: 800n, count: 4 },
        halfwayLeader: { count: 2, of: 4 },
      }),
    );
    expect(beside(t("stats.play.winningScore"))).toContain(notEnough);
    expect(beside(t("stats.play.winningScore"))).not.toContain("200");
    expect(beside(t("stats.play.halfway"))).toContain(notEnough);
    expect(beside(t("stats.play.halfway"))).not.toContain(percent(50));
  });

  it("shows them from 5", async () => {
    await open(
      someStats({
        winningScore: { total: 1000n, count: 5 },
        halfwayLeader: { count: 2, of: 5 },
      }),
    );
    expect(beside(t("stats.play.winningScore"))).toContain("200");
    expect(beside(t("stats.play.halfway"))).toContain(percent(40));
    expect(beside(t("stats.play.winningScore"))).not.toContain(notEnough);
    expect(beside(t("stats.play.halfway"))).not.toContain(notEnough);
  });

  describe("on an AI player's card", () => {
    const player = (instances: number) => ({
      personality: "reckoner",
      name: "Reckoner",
      version: { major: 2, minor: 0 },
      picked: { count: 1, of: instances },
      score: { total: BigInt(150 * instances), count: instances },
      won: { count: 1, of: instances },
      bidsMade: { count: 2, of: instances },
      beaten: compared([3, instances], [3, 9 - instances]),
    });

    it("holds back every figure from 4 instances, each by itself", async () => {
      await open(someStats({ aiPlayers: [player(4)] }));
      const card = aiCard(0);
      for (const label of ["score", "won", "bidsMade"] as const) {
        expect(inCard(card, t(`stats.ai.${label}`))).toBe(
          squash(t(`stats.ai.${label}`)) + notEnough,
        );
      }
      expect(card.textContent).not.toContain("25%");
      expect(figures(card, t("stats.ai.beaten"))).toEqual([
        notEnough,
        counted(60, 5),
      ]);
    });

    it("shows every figure from 5 instances", async () => {
      await open(someStats({ aiPlayers: [player(5)] }));
      const card = aiCard(0);
      // The share of the seats, 1 of 5.
      expect(squash(card.textContent)).toContain(percent(20));
      expect(inCard(card, t("stats.ai.score"))).toBe(
        squash(t("stats.ai.score")) + "150",
      );
      expect(inCard(card, t("stats.ai.won"))).toBe(
        squash(t("stats.ai.won")) + percent(20),
      );
      expect(inCard(card, t("stats.ai.bidsMade"))).toBe(
        squash(t("stats.ai.bidsMade")) + percent(40),
      );
      expect(figures(card, t("stats.ai.beaten"))).toEqual([
        percent(60),
        notEnough,
      ]);
    });
  });
});

describe("rounding", () => {
  it("rounds percentages halves up, for both parts", async () => {
    await open(
      someStats({
        bidsMade: compared([1, 8], [5, 8]),
        halfwayLeader: { count: 7, of: 8 },
        dealer: compared([1, 200], [1, 40]),
      }),
    );
    expect(bidsMadeTile()).toBe(bidsMadeText(percent(13), counted(63, 8)));
    expect(beside(t("stats.play.halfway"))).toContain(percent(88));
    expect(
      figures(tableTitled(t("stats.play.biddingLast")), t("stats.play.dealer")),
    ).toEqual([percent(1), counted(3, 40)]);
  });

  it("rounds means halves up", async () => {
    await open(someStats({ winningScore: { total: 1875n, count: 10 } }));
    expect(beside(t("stats.play.winningScore"))).toContain("188");
  });
});

describe("no figure is marked as better or worse", () => {
  /** A cell's markup with its figures taken out. */
  const shape = (cell: Element | undefined) =>
    (cell?.outerHTML ?? "").replace(/\d+(\.\d+)?/g, "#");

  it("draws the higher and the lower of a pair alike", async () => {
    await open(
      someStats({
        dealer: compared([80, 100], [20, 100]),
        notDealer: compared([20, 100], [80, 100]),
      }),
    );
    const rows = [
      ...tableTitled(t("stats.play.biddingLast")).querySelectorAll("tbody tr"),
    ];
    expect(rows).toHaveLength(2);
    const [first, second] = rows.map((row) => [...row.children]);
    expect(shape(first?.[1])).toBe(shape(second?.[1]));
    expect(shape(first?.[2])).toBe(shape(second?.[2]));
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

  it("names the viewer as You", async () => {
    await open(someStats());
    const text = beside(t("stats.records.longestRun"));
    expect(text).toContain(squash(t("stats.records.bids", { value: 13 })));
    expect(text).toContain(t("stats.you"));
    expect(text).not.toContain("Sam");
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

  it("shows no record label when nobody holds any", async () => {
    await open(someStats({ records: {} }));
    for (const label of RECORD_LABELS) {
      expect(screen.queryByText(t(label)), label).toBeNull();
    }
  });

  it("links to no game", async () => {
    await open(someStats());
    expect(within(main()).queryAllByRole("link")).toEqual([]);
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

describe("with no finished game", () => {
  it("says so and shows no section", async () => {
    await open(noStats());
    expect(screen.getByText(t("stats.empty"))).toBeTruthy();
    for (const key of [
      "stats.play.title",
      "stats.records.title",
      "stats.ai.title",
    ] as const) {
      expect(screen.queryByText(t(key)), key).toBeNull();
    }
    expect(within(main()).queryAllByRole("table")).toEqual([]);
    expect(within(main()).queryAllByRole("listitem")).toEqual([]);
    expect(within(main()).queryByText(t("stats.notEnough"))).toBeNull();
  });

  it("does not say so once one has finished", async () => {
    await open(sparseStats());
    expect(screen.queryByText(t("stats.empty"))).toBeNull();
    expect(screen.getByText(t("stats.play.title"))).toBeTruthy();
  });
});

describe("fetching", () => {
  const gamesShown = () => beside(t("stats.totals.games.label"));

  it("asks when the page opens and not again while it is open", async () => {
    let stats = someStats({ games: 7 });
    const s = setup(() => stats);
    await s.load();
    await s.flush();
    const sent = s.requests().length;
    expect(sent).toBeGreaterThan(0);

    stats = someStats({ games: 9 });
    await s.advance(10 * 60_000);
    act(() => {
      s.wake.fire();
    });
    await s.flush();
    expect(s.requests()).toHaveLength(sent);
    expect(gamesShown()).toContain("7");
  });

  it("asks again when the page is opened again", async () => {
    let stats = someStats({ games: 7 });
    const s = setup(() => stats);
    await s.load();
    await s.flush();
    const sent = s.requests().length;
    stats = someStats({ games: 9 });

    act(() => {
      s.history.push("/");
    });
    await s.flush();
    act(() => {
      s.history.push("/stats");
    });
    await s.flush();
    expect(s.requests().length).toBeGreaterThan(sent);
    expect(gamesShown()).toContain("9");
  });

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

  it("stops retrying once the page is left", async () => {
    const s = failing();
    await s.load();
    await s.advance(5_000);
    act(() => {
      s.history.push("/settings");
    });
    await s.flush();
    const sent = s.requests().length;
    await s.advance(60_000);
    expect(s.requests()).toHaveLength(sent);
  });
});

describe("getting to the page", () => {
  const banner = () => {
    const first = screen.getAllByRole("banner")[0];
    if (!first) throw new Error("no header");
    return first;
  };

  it("is by the brand menu's Stats entry", async () => {
    const s = await open(someStats(), { path: "/" });
    const button = within(banner()).getByRole("button", {
      name: t("header.brand.menu"),
    });
    fireEvent.click(button);
    const link = within(banner()).getByRole("link", {
      name: t("header.stats"),
    });
    expect(link.getAttribute("href")).toBe("/stats");
    fireEvent.click(link);
    await s.flush();
    expect(s.history.location.pathname).toBe("/stats");
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(screen.getByText(t("stats.play.title"))).toBeTruthy();
  });

  it("has a header trail reading Lobby / Stats", async () => {
    await open(someStats());
    const trail = screen.getByRole("navigation", {
      name: t("header.trail.label"),
    });
    expect(
      within(trail)
        .getByRole("link", { name: t("header.brand.lobby") })
        .getAttribute("href"),
    ).toBe("/");
    expect(within(trail).getByText(t("header.stats"))).toBeTruthy();
  });

  it("shows sign-in to someone signed out, and asks for no stats", async () => {
    const server = createFakeServer({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      },
      stats: { getStats: () => someStats() },
    });
    renderApp({ server, path: "/stats" });
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
    expect(screen.queryByText(t("stats.title"))).toBeNull();
    expect(
      server.received.filter((call) => call.procedure.endsWith("/GetStats")),
    ).toEqual([]);
  });
});

describe.each(LOCALES)("the page in %s", (locale) => {
  const translate = createTranslator({ locale, messages: MESSAGES[locale] });

  it("shows its headings, figures and missing figures in that language", async () => {
    await open(someStats({ dealer: compared([1, 4], [3, 5]) }), { locale });
    for (const key of [
      "stats.title",
      "stats.description",
      "stats.totals.games.label",
      "stats.play.title",
      "stats.play.byBid",
      "stats.play.byHandSize",
      "stats.play.biddingLast",
      "stats.play.trumpsChosen",
      "stats.play.madeAfterChoosing",
      "stats.records.title",
      "stats.records.highestScore",
      "stats.ai.title",
    ] as const) {
      expect(
        within(main()).getAllByText(translate(key)).length,
        key,
      ).toBeGreaterThan(0);
    }
    const table = tableTitled(translate("stats.play.biddingLast"));
    expect(figures(table, translate("stats.play.dealer"), translate)).toEqual([
      squash(translate("stats.notEnough")),
      squash(translate("stats.percent", { value: 60 })) +
        squash(translate("stats.of", { count: 5 })),
    ]);
    expect(
      within(
        screen.getByRole("navigation", {
          name: translate("header.trail.label"),
        }),
      ).getByText(translate("header.stats")),
    ).toBeTruthy();
  });

  it("says in that language that no game has finished", async () => {
    await open(noStats(), { locale });
    expect(screen.getByText(translate("stats.empty"))).toBeTruthy();
  });
});
