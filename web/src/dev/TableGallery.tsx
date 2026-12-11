import { useState } from "react";
import { IntlProvider } from "use-intl";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { PlayView } from "../table/PlayView";
import { FIXTURES } from "./galleryFixtures";
import styles from "./TableGallery.module.css";

/** The space the game room has, below the header, on a range of screens. */
const FRAMES = [
  { width: 320, height: 520 },
  { width: 390, height: 700 },
  { width: 700, height: 340 },
  { width: 820, height: 1000 },
  { width: 1280, height: 660 },
] as const;

/**
 * The table in each situation of the fixtures, in frames of several sizes,
 * with no server and no sign-in. Only development builds have it, at
 * `/dev/table`. `?fixture=<id>&width=<px>&height=<px>` shows one frame
 * alone at the top left, for a screenshot; `&locale=` chooses the language.
 */
export function TableGallery({ search }: { search: string }) {
  const params = new URLSearchParams(search);
  const requested = params.get("locale");
  const [locale, setLocale] = useState<Locale>(() =>
    pickLocale(requested ? [requested] : navigator.languages),
  );

  return (
    <IntlProvider locale={locale} messages={MESSAGES[locale]}>
      <Gallery params={params} locale={locale} setLocale={setLocale} />
    </IntlProvider>
  );
}

function Gallery({
  params,
  locale,
  setLocale,
}: {
  params: URLSearchParams;
  locale: Locale;
  setLocale: (locale: Locale) => void;
}) {
  const [fixtureId, setFixtureId] = useState(
    () => params.get("fixture") ?? FIXTURES[0]?.id,
  );
  const fixture = FIXTURES.find((each) => each.id === fixtureId) ?? FIXTURES[0];
  if (!fixture) return null;

  const pending = fixture.pending
    ? {
        move: fixture.pending,
        basedOn: fixture.game.version,
        sending: true,
      }
    : null;

  const width = Number(params.get("width"));
  const height = Number(params.get("height"));
  if (width > 0 && height > 0) {
    return (
      <div className={styles.frame} style={{ width, height }}>
        <PlayView snapshot={fixture.game} pending={pending} />
      </div>
    );
  }

  return (
    <main className={styles.gallery}>
      <h1>Table gallery</h1>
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
      {FRAMES.map((frame) => (
        <figure key={`${String(frame.width)}x${String(frame.height)}`}>
          <figcaption>
            {frame.width} × {frame.height}
          </figcaption>
          <div className={styles.frame} style={frame}>
            <PlayView snapshot={fixture.game} pending={pending} />
          </div>
        </figure>
      ))}
    </main>
  );
}
