// @vitest-environment jsdom
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { IntlProvider } from "use-intl";
import { describe, expect, it, vi } from "vitest";
import { AdminsOnly } from "../admin/AdminsOnly";
import { ApiError } from "../api/apiError";
import { GameMessage } from "../game/GameMessage";
import { LOCALES } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { NotFoundPage } from "../pages/NotFoundPage";
import controls from "../styles/controls.module.css";
import { settle } from "../test/fakeClock";
import { t } from "../test/renderApp";
import { Outdated } from "./Outdated";
import { StartFailed } from "./StartFailed";

const TRACE_ID = "fedcba9876543210fedcba9876543210";

/** Renders a page by itself, in English, inside a router for its links. */
function renderPage(page: ReactNode) {
  const router = createRouter({
    routeTree: createRootRoute({ component: () => page }),
    history: createMemoryHistory({ initialEntries: ["/elsewhere"] }),
  });
  render(
    <IntlProvider locale="en-GB" messages={MESSAGES["en-GB"]}>
      <RouterProvider router={router as never} />
    </IntlProvider>,
  );
}

/** The one level-1 heading of the page, once it is on screen. */
async function onlyTitle(): Promise<string | null> {
  await screen.findByRole("heading", { level: 1 });
  const headings = screen.getAllByRole("heading", { level: 1 });
  expect(headings).toHaveLength(1);
  return headings[0]?.textContent ?? null;
}

describe("a page that says something and links to the lobby", () => {
  it.each([
    {
      name: "GameMessage, notFound",
      page: <GameMessage text="notFound" />,
      title: t("game.notFound.title"),
      body: t("game.notFound.body"),
      link: t("game.lobby"),
    },
    {
      name: "GameMessage, unknown",
      page: <GameMessage text="unknown" />,
      title: t("game.unknown.title"),
      body: t("game.unknown.body"),
      link: t("game.lobby"),
    },
    {
      name: "NotFoundPage",
      page: <NotFoundPage />,
      title: t("notFound.title"),
      body: t("notFound.body"),
      link: t("notFound.lobby"),
    },
    {
      name: "AdminsOnly",
      page: <AdminsOnly />,
      title: t("admin.only.title"),
      body: t("admin.only.body"),
      link: t("notFound.lobby"),
    },
  ])(
    "$name has its heading, sentence and quiet lobby link",
    async ({ page, title, body, link }) => {
      renderPage(page);
      expect(await onlyTitle()).toBe(title);
      expect(screen.getByText(body)).toBeTruthy();
      const lobby = screen.getByRole("link", { name: link });
      expect(lobby.getAttribute("href")).toBe("/");
      expect(controls.quiet).toBeTruthy();
      expect(lobby.className).toBe(controls.quiet);
    },
  );
});

describe("the page for a failure to start", () => {
  it("has one heading, the error's message and trace id, and retries when asked", async () => {
    const onRetry = vi.fn();
    renderPage(
      <StartFailed
        retrying={false}
        error={new ApiError("INTERNAL", {}, TRACE_ID)}
        onRetry={onRetry}
      />,
    );
    expect(await onlyTitle()).toBe(t("startFailed.title"));
    expect(screen.getByText(t("errors.INTERNAL"))).toBeTruthy();
    expect(screen.getByText(TRACE_ID)).toBeTruthy();
    expect(onRetry).not.toHaveBeenCalled();

    fireEvent.click(
      screen.getByRole("button", { name: t("startFailed.retry") }),
    );
    expect(onRetry).toHaveBeenCalledTimes(1);
  });
});

describe("the page that is too old", () => {
  it("has one heading and its sentence, and reloads only when asked", async () => {
    const onReload = vi.fn();
    renderPage(<Outdated onReload={onReload} />);
    expect(await onlyTitle()).toBe(t("outdated.title"));
    expect(screen.getByText(t("outdated.body"))).toBeTruthy();
    await settle();
    expect(onReload).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: t("outdated.reload") }));
    expect(onReload).toHaveBeenCalledTimes(1);
  });
});

describe("the game messages in every language", () => {
  const cases = LOCALES.flatMap((locale) =>
    (["notFound", "unknown"] as const).flatMap((text) =>
      (["title", "body"] as const).map((part) => ({ locale, text, part })),
    ),
  );

  it.each(cases)(
    "has game.$text.$part in $locale",
    ({ locale, text, part }) => {
      const message = MESSAGES[locale].game[text][part];
      expect(message.trim()).not.toBe("");
      if (locale !== "en-GB") {
        expect(message).not.toBe(MESSAGES["en-GB"].game[text][part]);
      }
      if (part === "title") {
        expect(message.trimEnd().endsWith(".")).toBe(false);
      }
    },
  );
});
