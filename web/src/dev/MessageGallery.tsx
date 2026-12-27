import {
  createMemoryHistory,
  RouterContextProvider,
} from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { IntlProvider } from "use-intl";
import { AdminsOnly } from "../admin/AdminsOnly";
import { ApiError } from "../api/apiError";
import { Outdated } from "../app/Outdated";
import { createAppRouter } from "../app/router";
import { StartFailed } from "../app/StartFailed";
import { GameMessage } from "../game/GameMessage";
import { LockedGame } from "../game/LockedGame";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import type { EntryState } from "../live/entry";
import { NotFoundPage } from "../pages/NotFoundPage";
import own from "./HistoryGallery.module.css";
import styles from "./TableGallery.module.css";

/** The widths the pages are shown at. */
const WIDTHS = [320, 480, 1280] as const;

const nothing = () => undefined;

/** Keyed, since the page reads a failed code only as it opens. */
const locked = (key: string, entry: EntryState) => (
  <LockedGame key={key} entry={entry} onEnter={nothing} />
);

const startFailed = (retrying: boolean) => (
  <StartFailed
    error={new ApiError("INTERNAL", {}, "4bf92f3577b34da6a3ce929d0e0e4736")}
    retrying={retrying}
    onRetry={nothing}
  />
);

const FIXTURES: readonly {
  readonly id: string;
  readonly view: () => ReactNode;
}[] = [
  { id: "page not found", view: () => <NotFoundPage /> },
  { id: "admins only", view: () => <AdminsOnly /> },
  { id: "game not found", view: () => <GameMessage text="notFound" /> },
  { id: "game unknown", view: () => <GameMessage text="unknown" /> },
  { id: "start failed", view: () => startFailed(false) },
  { id: "start failed, retrying", view: () => startFailed(true) },
  { id: "outdated", view: () => <Outdated onReload={nothing} /> },
  { id: "join code", view: () => locked("empty", { status: "idle" }) },
  {
    id: "join code, checking",
    view: () =>
      locked("checking", { status: "entering", code: "ZZZ9", offered: false }),
  },
  {
    id: "join code, wrong",
    view: () =>
      locked("wrong", {
        status: "ended",
        code: "ZZZ9",
        error: new ApiError("WRONG_JOIN_CODE", {}, ""),
      }),
  },
];

/**
 * The pages that are one card with a few words, in each situation, at
 * several widths, with no server and no sign-in. Only development builds
 * have it, at `/dev/messages`. `?fixture=<id>&width=<px>` shows one alone,
 * for a screenshot; `&locale=` chooses the language, and `&theme=` and
 * `&scheme=` the look.
 */
export function MessageGallery({ search }: { search: string }) {
  const params = new URLSearchParams(search);
  const requested = params.get("locale");
  const [locale, setLocale] = useState<Locale>(() =>
    pickLocale(requested ? [requested] : navigator.languages),
  );
  const [fixtureId, setFixtureId] = useState(
    () => params.get("fixture") ?? FIXTURES[0]?.id,
  );
  // The screens' links need a router; this one's address is kept in memory.
  const [router] = useState(() => createAppRouter(createMemoryHistory()));
  const fixture = FIXTURES.find((each) => each.id === fixtureId) ?? FIXTURES[0];
  if (!fixture) return null;

  const width = Number(params.get("width"));
  const shown = (frameWidth: number) => (
    <div style={{ width: frameWidth, overflow: "auto" }}>
      <div className={own.frame}>{fixture.view()}</div>
    </div>
  );

  return (
    <RouterContextProvider router={router}>
      <IntlProvider locale={locale} messages={MESSAGES[locale]}>
        {width > 0 ? (
          shown(width)
        ) : (
          <main className={styles.gallery}>
            <h1>Message gallery</h1>
            <div className={styles.controls}>
              <label>
                Situation{" "}
                <select
                  value={fixture.id}
                  onChange={(event) => {
                    setFixtureId(event.target.value);
                  }}
                >
                  {FIXTURES.map((each) => (
                    <option key={each.id} value={each.id}>
                      {each.id}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Language{" "}
                <select
                  value={locale}
                  onChange={(event) => {
                    setLocale(pickLocale([event.target.value]));
                  }}
                >
                  {LOCALES.map((each) => (
                    <option key={each} value={each}>
                      {each}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            {WIDTHS.map((frameWidth) => (
              <figure key={frameWidth}>
                <figcaption>{frameWidth}</figcaption>
                {shown(frameWidth)}
              </figure>
            ))}
          </main>
        )}
      </IntlProvider>
    </RouterContextProvider>
  );
}
