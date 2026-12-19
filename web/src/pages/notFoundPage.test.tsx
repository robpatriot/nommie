// @vitest-environment jsdom
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import controls from "../styles/controls.module.css";
import { aUser, createFakeServer } from "../test/fakeServer";
import { renderApp, t } from "../test/renderApp";

describe("the not-found page's link", () => {
  it("has the quiet button's class from the shared controls", async () => {
    renderApp({
      server: createFakeServer({
        user: { getMe: () => ({ user: aUser() }) },
      }),
      path: "/no/such/page",
    });
    const link = await screen.findByRole("link", { name: t("notFound.lobby") });
    expect(controls.quiet).toBeTruthy();
    expect(link.classList.contains(controls.quiet ?? "")).toBe(true);
  });
});
