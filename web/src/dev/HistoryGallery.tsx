import {
  createMemoryHistory,
  RouterContextProvider,
} from "@tanstack/react-router";
import { useState } from "react";
import { IntlProvider } from "use-intl";
import { createAppRouter } from "../app/router";
import type { FinishedGame } from "../gen/nommie/v1/lobby_pb";
import { FinishedList } from "../history/FinishedList";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { FinishedPanel } from "../lobby/FinishedPanel";
import { finishedGameEntry } from "../test/finishedGames";
import { ai, human } from "../test/gameSnapshots";
import page from "../history/HistoryPage.module.css";
import own from "./HistoryGallery.module.css";
import styles from "./TableGallery.module.css";

/** The widths the rows are shown at. */
const WIDTHS = [320, 480, 900, 1280] as const;

/** The viewer's user id: Sam's in the fixtures. */
const VIEWER = 1n;

interface HistoryFixture {
  readonly id: string;
  readonly game: FinishedGame;
}

const FIXTURES: readonly HistoryFixture[] = [
  {
    id: "one winner, the viewer",
    game: finishedGameEntry(),
  },
  {
    id: "two winners",
    game: finishedGameEntry({
      scores: [110, 110, 95, 60],
      won: [true, true, false, false],
    }),
  },
  {
    id: "all four level",
    game: finishedGameEntry({
      scores: [90, 90, 90, 90],
      won: [true, true, true, true],
    }),
  },
  {
    id: "long names",
    game: finishedGameEntry({
      gameId: 123456789n,
      name: "The very long-running Thursday evening rematch of the season’s final",
      seats: [
        human(1, "Maximiliana Wolfeschlegelsteinhausen"),
        human(2, "Bartholomew Featherstonehaugh-Cholmondeley"),
        ai("Anastasia Konstantinopoulou"),
        human(4, "Guinevere Montgomery-Smythe"),
      ],
    }),
  },
  {
    id: "the viewer left, an AI in their seat",
    game: finishedGameEntry({
      seats: [
        ai("Sam", { displayName: "Orac" }),
        ai(),
        human(3, "Kim"),
        human(4, "Alex"),
      ],
      scores: [70, 85, 130, 101],
      won: [false, false, true, false],
    }),
  },
];

/**
 * The finished games' rows, as the lobby's panel and the history page show
 * them, in each situation of the fixtures, at several widths, with no
 * server and no sign-in. Only development builds have it, at
 * `/dev/history`. `?fixture=<id>&width=<px>` shows one alone, for a
 * screenshot; `&locale=` chooses the language, and `&theme=` and
 * `&scheme=` the look.
 */
export function HistoryGallery({ search }: { search: string }) {
  const params = new URLSearchParams(search);
  const requested = params.get("locale");
  const [locale, setLocale] = useState<Locale>(() =>
    pickLocale(requested ? [requested] : navigator.languages),
  );
  const [fixtureId, setFixtureId] = useState(
    () => params.get("fixture") ?? FIXTURES[0]?.id,
  );
  // The rows' links need a router; this one's address is kept in memory.
  const [router] = useState(() => createAppRouter(createMemoryHistory()));
  const fixture = FIXTURES.find((each) => each.id === fixtureId) ?? FIXTURES[0];
  if (!fixture) return null;

  const width = Number(params.get("width"));
  const shown = (frameWidth: number) => (
    <div style={{ width: frameWidth, overflow: "auto" }}>
      <FixtureView game={fixture.game} />
    </div>
  );

  return (
    <RouterContextProvider router={router}>
      <IntlProvider locale={locale} messages={MESSAGES[locale]}>
        {width > 0 ? (
          shown(width)
        ) : (
          <main className={styles.gallery}>
            <h1>History gallery</h1>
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

/** The lobby's panel, then the history page's column, each with the game. */
function FixtureView({ game }: { game: FinishedGame }) {
  return (
    <div className={own.frame}>
      <FinishedPanel games={[game]} query="" userId={VIEWER} />
      <div className={page.page}>
        <FinishedList games={[game]} userId={VIEWER} headingLevel={2} />
      </div>
    </div>
  );
}
