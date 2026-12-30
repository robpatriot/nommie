// @vitest-environment jsdom
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { SIGN_IN_PATH } from "../api/auth";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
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

const GAME_ADDRESSES = ["/games/7", "/games/7?code=K7M4"];

const OTHER_ADDRESSES = ["/", "/games/abc"];

describe("the sign-in card", () => {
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
});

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

describe("the cards beside it", () => {
  it("are not reachable, and only the link can take the focus", async () => {
    signedOut("/");
    const { link } = await page();

    expect(screen.queryAllByRole("img")).toHaveLength(0);
    // jsdom does not apply `inert`, so what is inside it is left out here.
    const focusable = [...document.body.querySelectorAll(FOCUSABLE)].filter(
      (element) => !element.closest("[inert]"),
    );
    expect(focusable).toEqual([link]);
  });
});
