import { createMemoryHistory } from "@tanstack/react-router";
import { render } from "@testing-library/react";
import { StrictMode } from "react";
import { createTranslator } from "use-intl";
import { vi } from "vitest";
import { createApp } from "../app/createApp";
import type { PauseSettings } from "../live/display";
import { MESSAGES } from "../i18n/messages";
import { createFakeClock, createFakeWake } from "./fakeClock";
import type { FakeServer } from "./fakeServer";

export interface RenderAppOptions {
  readonly server: FakeServer;
  /** The address the app opens at. */
  readonly path?: string;
  /** The browser's languages, most preferred first. */
  readonly languages?: readonly string[];
  /** What ending the session on the server does. It succeeds by default. */
  readonly signOut?: () => Promise<void>;
  /** When a completed trick is held on the table. The app's defaults unless given. */
  readonly pauses?: PauseSettings;
}

/**
 * Starts the whole app, as the page does, in React's strict mode, on the
 * fake server, with a fake
 * clock and fake wake-ups. Returns Testing Library's result, the history the
 * address is kept in, the sign-out call as a mock to inspect, and the clock
 * and wake-ups to drive. The jitter is always none.
 */
export function renderApp({
  server,
  path = "/",
  languages = ["en-GB"],
  signOut = () => Promise.resolve(),
  pauses,
}: RenderAppOptions) {
  const history = createMemoryHistory({ initialEntries: [path] });
  const signOutCall = vi.fn(signOut);
  const clock = createFakeClock();
  const wake = createFakeWake();
  const result = render(
    <StrictMode>
      {createApp({
        transport: server.transport,
        signOut: signOutCall,
        languages,
        history,
        clock,
        wake,
        random: () => 0.5,
        pauses,
      })}
    </StrictMode>,
  );
  return { ...result, history, signOut: signOutCall, clock, wake };
}

/**
 * The en-GB text of a message. Tests find what is on screen by it, so that a
 * change of wording changes no test.
 */
export const t = createTranslator({
  locale: "en-GB",
  messages: MESSAGES["en-GB"],
});
