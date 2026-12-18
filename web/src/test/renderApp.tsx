import { createMemoryHistory } from "@tanstack/react-router";
import { act, render } from "@testing-library/react";
import { StrictMode } from "react";
import { createTranslator } from "use-intl";
import { vi } from "vitest";
import { createApp } from "../app/createApp";
import { MESSAGES } from "../i18n/messages";
import { createFakeClock, createFakeWake } from "./fakeClock";
import { createFakeScheme } from "./fakeScheme";
import type { FakeServer } from "./fakeServer";
import { createMemoryStorage } from "./memoryStorage";

export interface RenderAppOptions {
  readonly server: FakeServer;
  /** The address the app opens at. */
  readonly path?: string;
  /** The browser's languages, most preferred first. */
  readonly languages?: readonly string[];
  /** What ending the session on the server does. It succeeds by default. */
  readonly signOut?: () => Promise<void>;
  /** The browser's storage. An empty one of the test's own unless given. */
  readonly storage?: Storage;
  /** The device's colour scheme at the start. Light unless given. */
  readonly scheme?: "light" | "dark";
}

/**
 * Starts the whole app, as the page does, in React's strict mode, on the
 * fake server, with a fake
 * clock and fake wake-ups. Returns Testing Library's result, the history the
 * address is kept in, the sign-out call and the page's reload as mocks to
 * inspect, the clock
 * and wake-ups to drive, the storage, and `setScheme`, which changes the
 * device's colour scheme. The jitter is always none.
 */
export function renderApp({
  server,
  path = "/",
  languages = ["en-GB"],
  signOut = () => Promise.resolve(),
  storage = createMemoryStorage(),
  scheme = "light",
}: RenderAppOptions) {
  const history = createMemoryHistory({ initialEntries: [path] });
  const signOutCall = vi.fn(signOut);
  const reload = vi.fn<() => void>();
  const clock = createFakeClock();
  const wake = createFakeWake();
  const systemScheme = createFakeScheme(scheme);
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
        storage,
        systemScheme,
        reload,
      })}
    </StrictMode>,
  );
  const setScheme = (next: "light" | "dark") => {
    act(() => {
      systemScheme.set(next);
    });
  };
  return {
    ...result,
    history,
    signOut: signOutCall,
    reload,
    clock,
    wake,
    storage,
    setScheme,
  };
}

/**
 * The en-GB text of a message. Tests find what is on screen by it, so that a
 * change of wording changes no test.
 */
export const t = createTranslator({
  locale: "en-GB",
  messages: MESSAGES["en-GB"],
});
