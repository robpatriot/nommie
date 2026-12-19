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

describe("the sign-in card", () => {
  it("holds the title, the prompt and the link, in that order, in one panel", async () => {
    signedOut("/somewhere");
    const prompt = await screen.findByText(t("signIn.prompt"));
    const title = screen.getByRole("heading", {
      level: 1,
      name: t("app.name"),
    });
    const link = screen.getByRole("link", { name: t("signIn.button") });

    expect(title.textContent).toContain("Nommie");
    expect(follows(title, prompt)).toBe(true);
    expect(follows(prompt, link)).toBe(true);
    const card = title.parentElement as HTMLElement;
    expect(card.contains(prompt)).toBe(true);
    expect(card.contains(link)).toBe(true);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("keeps the link's address", async () => {
    signedOut("/somewhere?x=1");
    const link = await screen.findByRole("link", { name: t("signIn.button") });
    const url = new URL(link.getAttribute("href") ?? "", "http://localhost");
    expect(url.pathname).toBe(SIGN_IN_PATH);
    expect(url.searchParams.get("return_to")).toBe("/somewhere?x=1");
  });

  it.each(["cancelled", "restricted", "unverified", "failed"] as const)(
    "puts the %s message after the title and before the prompt",
    async (reason) => {
      signedOut(`/?sign_in_error=${reason}`);
      const prompt = await screen.findByText(t("signIn.prompt"));
      const title = screen.getByRole("heading", {
        level: 1,
        name: t("app.name"),
      });
      const link = screen.getByRole("link", { name: t("signIn.button") });
      const alert = screen.getByRole("alert");

      expect(alert.textContent).toBe(t(`signIn.failed.${reason}`));
      expect(follows(title, alert)).toBe(true);
      expect(follows(alert, prompt)).toBe(true);
      expect(follows(prompt, link)).toBe(true);
      const card = title.parentElement as HTMLElement;
      expect(card.contains(alert)).toBe(true);
    },
  );
});
