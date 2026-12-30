import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { IntlProvider } from "use-intl";
import { Trump } from "../gen/nommie/v1/game_pb";
import { TallySchema, type GetStatsResponse } from "../gen/nommie/v1/stats_pb";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { StatsView } from "../stats/StatsPage";
import { noStats, someStats, sparseStats } from "../test/stats";
import frame from "./HistoryGallery.module.css";
import styles from "./TableGallery.module.css";

/** The widths the page is shown at. */
const WIDTHS = [320, 480, 900, 1280] as const;

/** The viewer's user id, as the fixtures have it. */
const VIEWER = 1n;

const LONG_NAME = "Wolfeschlegelsteinha";

function longNames(): GetStatsResponse {
  const stats = someStats();
  for (const record of [
    stats.records?.highestScore,
    stats.records?.biggestWin,
  ]) {
    if (record) record.displayName = LONG_NAME;
  }
  const { characters, leaderboard } = stats;
  for (const named of [
    characters?.boldest,
    characters?.mostCautious,
    characters?.zeroSpecialist,
    characters?.trumpDevotee,
    ...(leaderboard?.places ?? []),
  ]) {
    // Nobody is the viewer, whose name would not be shown.
    if (named) {
      named.displayName = LONG_NAME;
      named.userId += 100n;
    }
  }
  if (characters?.trumpDevotee) characters.trumpDevotee.trump = Trump.NONE;
  // As wide as the figures get in years of play.
  const first = leaderboard?.places[0];
  if (first?.won) first.won = create(TallySchema, { count: 118, of: 250 });
  // The viewer does not qualify.
  if (leaderboard) leaderboard.callerGames = 3;
  return stats;
}

const FIXTURES: readonly {
  readonly id: string;
  readonly stats: GetStatsResponse;
}[] = [
  { id: "full", stats: someStats() },
  { id: "one game", stats: sparseStats() },
  { id: "no games", stats: noStats() },
  { id: "long names", stats: longNames() },
];

/**
 * The stats page in each situation of the fixtures, at several widths, with
 * no server and no sign-in. Only development builds have it, at
 * `/dev/stats`. `?fixture=<id>&width=<px>` shows one alone, for a
 * screenshot; `&locale=` chooses the language, and `&theme=` and
 * `&scheme=` the look.
 */
export function StatsGallery({ search }: { search: string }) {
  const params = new URLSearchParams(search);
  const requested = params.get("locale");
  const [locale, setLocale] = useState<Locale>(() =>
    pickLocale(requested ? [requested] : navigator.languages),
  );
  const [fixtureId, setFixtureId] = useState(
    () => params.get("fixture") ?? FIXTURES[0]?.id,
  );
  const fixture = FIXTURES.find((each) => each.id === fixtureId) ?? FIXTURES[0];
  if (!fixture) return null;

  const width = Number(params.get("width"));
  const shown = (frameWidth: number) => (
    <div className={frame.frame} style={{ width: frameWidth }}>
      <StatsView stats={fixture.stats} userId={VIEWER} />
    </div>
  );

  return (
    <IntlProvider locale={locale} messages={MESSAGES[locale]}>
      {width > 0 ? (
        shown(width)
      ) : (
        <main className={styles.gallery}>
          <h1>Stats gallery</h1>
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
  );
}
