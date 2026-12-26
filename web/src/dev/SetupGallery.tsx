import { create } from "@bufbuild/protobuf";
import {
  createMemoryHistory,
  RouterContextProvider,
} from "@tanstack/react-router";
import { useState } from "react";
import { IntlProvider } from "use-intl";
import { ApiError } from "../api/apiError";
import { createAppRouter } from "../app/router";
import { JoinOption, Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import { UserSchema } from "../gen/nommie/v1/user_pb";
import { LockedGame } from "../game/LockedGame";
import { Setup } from "../game/Setup";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import type { EntryState } from "../live/entry";
import { ai, human, pregameGame } from "../test/gameSnapshots";
import styles from "./TableGallery.module.css";

/** The widths the setup screen is shown at. */
const WIDTHS = [320, 390, 700, 1280] as const;

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");
const LEE = human(3, "Lee");
const ROBIN = human(4, "Robin");

interface SetupFixture {
  readonly id: string;
  readonly game: GameSnapshot;
  /** The signed-in user's id. */
  readonly userId: number;
}

/** The page shown in place of a locked game, until its code is given. */
interface LockedFixture {
  readonly id: string;
  readonly entry: EntryState;
}

const FIXTURES: readonly (SetupFixture | LockedFixture)[] = [
  {
    id: "host",
    game: pregameGame({
      seats: [SAM, ai(), KIM, null],
      ready: [Seat.SEAT_3],
      viewer: Seat.SEAT_1,
    }),
    userId: 1,
  },
  {
    id: "locked game",
    game: pregameGame({
      seats: [SAM, ai(), KIM, null],
      ready: [Seat.SEAT_3],
      viewer: Seat.SEAT_1,
      joinCode: "K7M4",
    }),
    userId: 1,
  },
  {
    id: "seated player",
    game: pregameGame({
      seats: [SAM, ai(), KIM, null],
      ready: [Seat.SEAT_3],
      viewer: Seat.SEAT_3,
    }),
    userId: 2,
  },
  {
    id: "visitor, free seat",
    game: pregameGame({ seats: [SAM, KIM, null, null] }),
    userId: 9,
  },
  {
    id: "visitor, AI seat",
    game: pregameGame({ seats: [SAM, KIM, ai(), LEE] }),
    userId: 9,
  },
  {
    id: "visitor, full",
    game: pregameGame({ seats: [SAM, KIM, LEE, ROBIN] }),
    userId: 9,
  },
  {
    id: "ready to start",
    game: pregameGame({
      seats: [
        SAM,
        ai(),
        KIM,
        ai(undefined, {
          personality: "random",
          name: "Random",
          minor: 10,
          displayName: "Konrad",
        }),
      ],
      ready: [Seat.SEAT_1, Seat.SEAT_3],
      viewer: Seat.SEAT_1,
      join: JoinOption.NOT_OFFERED,
    }),
    userId: 1,
  },
  {
    id: "AI player no longer available",
    game: pregameGame({
      seats: [
        SAM,
        ai(),
        KIM,
        ai(undefined, {
          personality: "retired",
          name: "",
          displayName: "Hedy",
        }),
      ],
      ready: [Seat.SEAT_1, Seat.SEAT_3],
      viewer: Seat.SEAT_1,
      join: JoinOption.NOT_OFFERED,
      unoffered: [Seat.SEAT_4],
    }),
    userId: 1,
  },
  { id: "join code", entry: { status: "idle" } },
  {
    id: "join code, checking",
    entry: { status: "entering", code: "ZZZ9", offered: false },
  },
  {
    id: "join code, wrong",
    entry: {
      status: "ended",
      code: "ZZZ9",
      error: new ApiError("WRONG_JOIN_CODE", {}, ""),
    },
  },
];

/**
 * The setup screen in each situation of the fixtures, and the page that asks
 * for a locked game's code, at several widths, with no server and no sign-in.
 * Only development builds have it, at `/dev/setup`.
 * `?fixture=<id>&width=<px>` shows one alone, for a screenshot; `&locale=`
 * chooses the language, and `&theme=` and `&scheme=` the look.
 */
export function SetupGallery({ search }: { search: string }) {
  const params = new URLSearchParams(search);
  const requested = params.get("locale");
  const [locale, setLocale] = useState<Locale>(() =>
    pickLocale(requested ? [requested] : navigator.languages),
  );
  const [fixtureId, setFixtureId] = useState(
    () => params.get("fixture") ?? FIXTURES[0]?.id,
  );
  const [router] = useState(() => createAppRouter(createMemoryHistory()));
  const fixture = FIXTURES.find((each) => each.id === fixtureId) ?? FIXTURES[0];
  if (!fixture) return null;

  const width = Number(params.get("width"));
  const shown = (frameWidth: number) => (
    <div
      className={styles.frame}
      style={{ width: frameWidth, overflow: "auto" }}
    >
      {"entry" in fixture ? (
        <RouterContextProvider router={router}>
          <LockedGame
            key={fixture.id}
            entry={fixture.entry}
            onEnter={() => undefined}
          />
        </RouterContextProvider>
      ) : (
        <SetupFixtureView fixture={fixture} />
      )}
    </div>
  );

  return (
    <IntlProvider locale={locale} messages={MESSAGES[locale]}>
      {width > 0 ? (
        shown(width)
      ) : (
        <main className={styles.gallery}>
          <h1>Setup gallery</h1>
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

function SetupFixtureView({ fixture }: { fixture: SetupFixture }) {
  const state = fixture.game.state;
  if (state.case !== "pregame") return null;
  return (
    <Setup
      snapshot={fixture.game}
      pregame={state.value}
      user={create(UserSchema, {
        id: BigInt(fixture.userId),
        displayName: "Viewer",
      })}
      control={{
        action: null,
        run: () => Promise.resolve(false),
        onHome: () => undefined,
      }}
      notify={() => undefined}
    />
  );
}
