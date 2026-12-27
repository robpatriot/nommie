// @vitest-environment jsdom
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { SIGN_IN_PATH } from "../api/auth";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { MESSAGES } from "../i18n/messages";
import { createFakeServer, serverError } from "../test/fakeServer";
import { renderApp, t } from "../test/renderApp";

function signedOut(path: string) {
  renderApp({
    server: createFakeServer({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      },
    }),
    path,
  });
}

const follows = (a: Node, b: Node) =>
  Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

/** Waits for the signed-out page and returns what every address shows. */
async function page() {
  const link = await screen.findByRole("link", { name: t("signIn.button") });
  const headings = screen.getAllByRole("heading", { level: 1 });
  expect(headings).toHaveLength(1);
  const title = screen.getByRole("heading", { level: 1, name: t("app.name") });
  const greeting = screen.getByText(t("signIn.prompt"));
  return { title, greeting, link };
}

function expectInOrderInTheCard(title: HTMLElement, ...rest: HTMLElement[]) {
  const card = title.parentElement as HTMLElement;
  let before = title;
  for (const element of rest) {
    expect(follows(before, element)).toBe(true);
    expect(card.contains(element)).toBe(true);
    before = element;
  }
}

const GAME_ADDRESSES = [
  "/games/7",
  "/games/7?code=K7M4",
  "/games/7?x=1",
  "/games/7?sign_in_error=cancelled",
  // The largest id there is.
  "/games/9223372036854775807",
];

const OTHER_ADDRESSES = [
  "/",
  "/somewhere",
  "/somewhere?x=1",
  "/games",
  "/games/abc",
  "/games/0",
  "/games/-1",
  "/games/1.5",
  // One above the largest id.
  "/games/9223372036854775808",
  "/games/abc?code=K7M4",
  "/games/7/more",
  "/?game=7",
];

describe("the sign-in card", () => {
  it("greets with the words asked for in en-GB", () => {
    expect(t("signIn.prompt")).toBe("Pull up a chair.");
  });

  // That the other languages have the same keys is checked with the messages.
  it("has the greeting and both lines in en-GB", () => {
    expect(Object.keys(MESSAGES["en-GB"].signIn)).toEqual(
      expect.arrayContaining(["prompt", "line", "game"]),
    );
    expect(t("signIn.game")).not.toBe(t("signIn.line"));
  });

  it.each(GAME_ADDRESSES)(
    "shows the game's line, and only it, at %s",
    async (path) => {
      signedOut(path);
      const { title, greeting, link } = await page();
      const line = screen.getByText(t("signIn.game"));
      expect(screen.queryByText(t("signIn.line"))).toBeNull();
      expectInOrderInTheCard(title, greeting, line, link);
    },
  );

  it.each(OTHER_ADDRESSES)(
    "shows the general line, and only it, at %s",
    async (path) => {
      signedOut(path);
      const { title, greeting, link } = await page();
      const line = screen.getByText(t("signIn.line"));
      expect(screen.queryByText(t("signIn.game"))).toBeNull();
      expectInOrderInTheCard(title, greeting, line, link);
      expect(screen.queryByRole("alert")).toBeNull();
    },
  );

  it("returns to a locked game with its code and without the failure", async () => {
    signedOut("/games/7?code=K7M4&sign_in_error=failed");
    const { link } = await page();
    const url = new URL(link.getAttribute("href") ?? "", "http://localhost");
    expect(url.pathname).toBe(SIGN_IN_PATH);
    expect(url.searchParams.get("return_to")).toBe("/games/7?code=K7M4");
  });

  describe.each([
    ["/", "signIn.line"],
    ["/games/7", "signIn.game"],
  ] as const)("after a failed sign-in at %s", (path, lineKey) => {
    it.each(["cancelled", "restricted", "unverified", "failed"] as const)(
      "puts the %s message after the title and before the greeting",
      async (reason) => {
        signedOut(`${path}?sign_in_error=${reason}`);
        const { title, greeting, link } = await page();
        const alert = screen.getByRole("alert");
        const line = screen.getByText(t(lineKey));

        expect(alert.textContent).toBe(t(`signIn.failed.${reason}`));
        expectInOrderInTheCard(title, alert, greeting, line, link);
      },
    );
  });
});

const RANKS = [
  "two",
  "three",
  "four",
  "five",
  "six",
  "seven",
  "eight",
  "nine",
  "ten",
  "jack",
  "queen",
  "king",
  "ace",
];
const SUITS = ["spades", "hearts", "clubs", "diamonds"] as const;
const DECK = SUITS.flatMap((suit) =>
  RANKS.map((rank) => t("cards.name", { rank, suit })),
);

const FOCUSABLE = [
  "a[href]",
  "area[href]",
  "button",
  "input",
  "select",
  "textarea",
  "summary",
  "iframe",
  "audio[controls]",
  "video[controls]",
  "[tabindex]",
  "[contenteditable]",
].join(",");

describe.each(["/", "/games/7", "/?sign_in_error=failed"])(
  "the cards at %s",
  (path) => {
    it("are twenty different cards, five in each of four hands", async () => {
      signedOut(path);
      await page();
      // Hidden from assistive technology, so asked for as hidden.
      const cards = screen.getAllByRole("img", { hidden: true });
      const names = cards.map((card) => card.getAttribute("aria-label") ?? "");

      expect(cards).toHaveLength(20);
      expect(new Set(names).size).toBe(20);
      for (const name of names) {
        expect(DECK).toContain(name);
      }
      // A hand holds a box for each card, and the box holds the card.
      const hands = new Map<Element | null | undefined, number>();
      for (const card of cards) {
        const hand = card.parentElement?.parentElement;
        hands.set(hand, (hands.get(hand) ?? 0) + 1);
      }
      expect([...hands.values()]).toEqual([5, 5, 5, 5]);
    });

    it("are not reachable, and only the link can take the focus", async () => {
      signedOut(path);
      const { link } = await page();

      expect(screen.queryAllByRole("img")).toHaveLength(0);
      // jsdom does not apply `inert`, so what is inside it is left out here.
      const focusable = [...document.body.querySelectorAll(FOCUSABLE)].filter(
        (element) => !element.closest("[inert]"),
      );
      expect(focusable).toEqual([link]);
    });
  },
);
