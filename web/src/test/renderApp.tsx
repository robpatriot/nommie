import { createMemoryHistory } from "@tanstack/react-router";
import { render } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { vi } from "vitest";
import { createApp } from "../app/createApp";
import { MESSAGES } from "../i18n/messages";
import type { FakeServer } from "./fakeServer";

export interface RenderAppOptions {
  readonly server: FakeServer;
  /** The address the app opens at. */
  readonly path?: string;
  /** The browser's languages, most preferred first. */
  readonly languages?: readonly string[];
  /** What ending the session on the server does. It succeeds by default. */
  readonly signOut?: () => Promise<void>;
}

/**
 * Starts the whole app, as the page does, on the fake server. Returns
 * Testing Library's result, the history the address is kept in, and the
 * sign-out call as a mock to inspect.
 */
export function renderApp({
  server,
  path = "/",
  languages = ["en-GB"],
  signOut = () => Promise.resolve(),
}: RenderAppOptions) {
  const history = createMemoryHistory({ initialEntries: [path] });
  const signOutCall = vi.fn(signOut);
  const result = render(
    createApp({
      transport: server.transport,
      signOut: signOutCall,
      languages,
      history,
    }),
  );
  return { ...result, history, signOut: signOutCall };
}

/**
 * The en-GB text of a message. Tests find what is on screen by it, so that a
 * change of wording changes no test.
 */
export const t = createTranslator({
  locale: "en-GB",
  messages: MESSAGES["en-GB"],
});
