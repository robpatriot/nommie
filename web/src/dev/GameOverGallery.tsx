import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { IntlProvider } from "use-intl";
import {
  OccupantSchema,
  Seat,
  Trump,
  type GameSnapshot,
  type RoundResult,
} from "../gen/nommie/v1/game_pb";
import { UserSchema } from "../gen/nommie/v1/user_pb";
import { Abandoned, GameOver } from "../game/GameOver";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import {
  abandonedGame,
  ai,
  finishedGame,
  human,
  roundResult,
} from "../test/gameSnapshots";
import styles from "./TableGallery.module.css";

/** The widths the pages are shown at. */
const WIDTHS = [320, 480, 900, 1280] as const;

const TRUMPS = [Trump.SPADES, Trump.HEARTS, Trump.CLUBS, Trump.DIAMONDS];
const CHOOSERS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4];

/** A round in which `made` says who made their bid; points follow from it. */
function round(
  index: number,
  made: readonly boolean[],
  options: { trump?: Trump; chooser?: Seat } = {},
): RoundResult {
  const tricks = [3, 2, 1, 0].map((each) => (each + index) % 4);
  return roundResult({
    dealer: CHOOSERS[index % 4],
    handSize: 6,
    bids: tricks,
    tricks,
    made: [...made],
    scores: tricks.map((won, seat) => won + (made[seat] ? 10 : 0)),
    trump: options.trump ?? TRUMPS[index % 4],
    trumpChooser: options.chooser ?? CHOOSERS[(index + 1) % 4],
  });
}

/** Rounds in which each seat makes its bid in turn, with the totals. */
function rounds(count: number) {
  const completed = Array.from({ length: count }, (_, index) =>
    round(
      index,
      [0, 1, 2, 3].map((seat) => (index + seat) % 3 !== 0),
    ),
  );
  const totals = [0, 0, 0, 0];
  for (const result of completed) {
    result.scores.forEach((points, seat) => {
      totals[seat] = (totals[seat] ?? 0) + points;
    });
  }
  return { completed, totals };
}

interface GameOverFixture {
  readonly id: string;
  readonly game: GameSnapshot;
  readonly admin: boolean;
}

const FIXTURES: readonly GameOverFixture[] = [
  {
    id: "one winner, the viewer",
    game: finishedGame({
      ...rounds(5),
      seats: [
        ai(),
        human(1, "Sam"),
        human(3, "Kim"),
        ai(undefined, { displayName: "Grace" }),
      ],
      viewer: Seat.SEAT_2,
      winners: [Seat.SEAT_2],
    }),
    admin: false,
  },
  {
    id: "two winners",
    game: finishedGame({
      ...rounds(4),
      viewer: Seat.SEAT_3,
      winners: [Seat.SEAT_2, Seat.SEAT_3],
    }),
    admin: false,
  },
  {
    id: "all four level",
    game: finishedGame({
      completed: [round(0, [true, true, true, true])],
      totals: [13, 13, 13, 13],
      viewer: Seat.SEAT_1,
      winners: CHOOSERS,
    }),
    admin: false,
  },
  {
    id: "26 rounds, admin spectator",
    game: finishedGame({ ...rounds(26), winners: [Seat.SEAT_2] }),
    admin: true,
  },
  {
    id: "ties in both highlights",
    game: finishedGame({
      completed: [
        round(0, [true, false, true, false], {
          trump: Trump.SPADES,
          chooser: Seat.SEAT_1,
        }),
        round(1, [true, true, false, false], {
          trump: Trump.NONE,
          chooser: Seat.SEAT_3,
        }),
      ],
      totals: [24, 13, 11, 1],
      viewer: Seat.SEAT_3,
    }),
    admin: false,
  },
  {
    id: "abandoned, AI for someone",
    game: abandonedGame({
      seats: [
        human(1, "Sam"),
        ai(),
        ai("Kim", { displayName: "Colossus" }),
        ai(undefined, { displayName: "Ada" }),
      ],
      awayFrom: Seat.SEAT_3,
    }),
    admin: false,
  },
  {
    id: "abandoned, admin",
    game: abandonedGame({
      seats: [
        human(1, "Sam"),
        create(OccupantSchema, {}),
        ai(),
        ai("Kim", { displayName: "Marvin" }),
      ],
    }),
    admin: true,
  },
];

/**
 * The finished and abandoned games' pages in each situation of the
 * fixtures, at several widths, with no server and no sign-in. Only
 * development builds have it, at `/dev/gameover`.
 * `?fixture=<id>&width=<px>` shows one alone, for a screenshot; `&locale=`
 * chooses the language, and `&theme=` and `&scheme=` the look.
 */
export function GameOverGallery({ search }: { search: string }) {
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
    <div
      className={styles.frame}
      style={{ width: frameWidth, overflow: "auto" }}
    >
      <FixtureView fixture={fixture} />
    </div>
  );

  return (
    <IntlProvider locale={locale} messages={MESSAGES[locale]}>
      {width > 0 ? (
        shown(width)
      ) : (
        <main className={styles.gallery}>
          <h1>Game Over gallery</h1>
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

function FixtureView({ fixture }: { fixture: GameOverFixture }) {
  const user = create(UserSchema, {
    id: 1n,
    displayName: "Viewer",
    admin: fixture.admin,
  });
  const control = {
    action: null,
    run: () => Promise.resolve(false),
    onHome: () => undefined,
  };
  const state = fixture.game.state;
  switch (state.case) {
    case "finished":
      return state.value.game ? (
        <GameOver
          snapshot={fixture.game}
          game={state.value.game}
          winners={state.value.winners}
          user={user}
          control={control}
        />
      ) : null;
    case "abandoned":
      return (
        <Abandoned
          snapshot={fixture.game}
          seats={state.value.seats}
          user={user}
          control={control}
        />
      );
    default:
      return null;
  }
}
