import { useState } from "react";
import { IntlProvider } from "use-intl";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import { PlayView, useNameWords } from "../table/PlayView";
import { RoundSheet } from "../table/RoundHistory";
import { seatNames } from "../table/seatNames";
import { progressOf, tableModel } from "../table/tableModel";
import { FIXTURES } from "./galleryFixtures";
import styles from "./TableGallery.module.css";

/** The widths the round history's sheet is shown at. */
const SHEET_WIDTHS = [320, 480, 900] as const;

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
 * alone at the top left, for a screenshot; `&locale=` chooses the language,
 * `&theme=` and `&scheme=` the look, and `&confirm=off` shows the hand that
 * plays a card at one press.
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

  const confirm = params.get("confirm") !== "off";
  const width = Number(params.get("width"));
  const height = Number(params.get("height"));
  if (fixture.history && width > 0) {
    return (
      <div className={styles.sheet} style={{ width }}>
        <Sheet game={fixture.game} />
      </div>
    );
  }
  if (width > 0 && height > 0) {
    return (
      <div className={styles.frame} style={{ width, height }}>
        <PlayView
          snapshot={fixture.game}
          hold={fixture.hold}
          pending={pending}
          confirm={confirm}
        />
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
      {fixture.history
        ? SHEET_WIDTHS.map((sheetWidth) => (
            <figure key={sheetWidth}>
              <figcaption>{sheetWidth}</figcaption>
              <div className={styles.sheet} style={{ width: sheetWidth }}>
                <Sheet game={fixture.game} />
              </div>
            </figure>
          ))
        : FRAMES.map((frame) => (
            <figure key={`${String(frame.width)}x${String(frame.height)}`}>
              <figcaption>
                {frame.width} × {frame.height}
              </figcaption>
              <div className={styles.frame} style={frame}>
                <PlayView
                  snapshot={fixture.game}
                  hold={fixture.hold}
                  pending={pending}
                  confirm={confirm}
                />
              </div>
            </figure>
          ))}
    </main>
  );
}

/**
 * The round history's sheet alone, outside its dialog: a modal dialog is
 * sized to the window, not to a frame.
 */
function Sheet({ game }: { game: GameSnapshot }) {
  const words = useNameWords();
  const model = tableModel(
    game,
    seatNames(progressOf(game)?.seats ?? [], words),
  );
  if (!model) return null;
  return <RoundSheet seats={model.seats} rounds={model.completed} />;
}
