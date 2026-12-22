import { useId, type ReactNode } from "react";
import { useFormatter, useTranslations } from "use-intl";
import {
  Seat,
  type GameProgress,
  type GameSnapshot,
  type Occupant,
} from "../gen/nommie/v1/game_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import { trumpSuit } from "../table/cards";
import { StandInLabel } from "../table/AiLabel";
import { PlayerName } from "../table/PlayerName";
import { suitSymbol } from "../table/PlayingCard";
import { useNameWords } from "../table/PlayView";
import { Scoreboard } from "../table/Scoreboard";
import { seatNames, type SeatName } from "../table/seatNames";
import {
  historyOf,
  seatAfter,
  seatViews,
  standingSeat,
  type SeatView,
} from "../table/tableModel";
import { gameStats, type GameStats, type SeatStats } from "./gameStats";
import { DeleteButton, LeaveButton, type RoomControl } from "./RoomButtons";
import tiles from "./ActionTile.module.css";
import styles from "./GameOver.module.css";

/** A game that is over is no round's: no dealer, no turn, no bids. */
const NO_ROUND = {
  dealer: Seat.SEAT_UNSPECIFIED,
  toAct: null,
  bids: [null, null, null, null],
  won: null,
  winner: null,
  results: null,
} as const;

/**
 * A finished game: who won, how each player did over the game, the scores
 * with the round history, and a way home. It uses no services, so the
 * gallery can show it: what it does goes through `control`.
 */
export function GameOver({
  snapshot,
  game,
  winners,
  user,
  control,
}: {
  snapshot: GameSnapshot;
  /** The finished state's progress. */
  game: GameProgress;
  winners: readonly Seat[];
  user: User;
  control: RoomControl;
}) {
  const t = useTranslations("gameOver");
  const format = useFormatter();
  const playersId = useId();
  const names = seatNames(game.seats, useNameWords());
  const seats = seatViews(snapshot, game, names, NO_ROUND);
  const stats = gameStats(game);

  // Every seat a winner says no more than none: nobody is marked then.
  const listed = new Set(winners);
  const won = seats.filter((each) => listed.has(each.seat));
  const marked = won.length < seats.length ? won : [];
  const isWinner = (seat: Seat) => marked.some((each) => each.seat === seat);

  return (
    <main className={styles.page}>
      <OverHeader
        kicker={t("kicker")}
        title={snapshot.name}
        description={t("description", { rounds: stats.rounds })}
      >
        {marked.length > 0 && (
          <Labelled
            className={styles.chip}
            label={marked.length === 1 ? t("winner") : t("winners")}
          >
            <span className={styles.names}>
              {format.list(
                marked.map((each) => (
                  <PlayerName key={each.seat} seat={each} />
                )),
                { type: "conjunction" },
              )}
            </span>
          </Labelled>
        )}
      </OverHeader>
      <div className={styles.parts}>
        <div className={styles.stats}>
          <Highlights stats={stats} seats={seats} />
          <section className={styles.section}>
            <h2 className={styles.label} id={playersId}>
              {t("stats.playerStats")}
            </h2>
            <ul className={styles.players} aria-labelledby={playersId}>
              {seats.map((view) => {
                const seatStats = stats.seats[view.seat - 1];
                if (!seatStats) return null;
                return (
                  <PlayerCard
                    key={view.seat}
                    view={view}
                    stats={seatStats}
                    rounds={stats.rounds}
                    winner={isWinner(view.seat)}
                  />
                );
              })}
            </ul>
          </section>
        </div>
        <div className={styles.aside}>
          <div className={styles.card}>
            <Scoreboard seats={seats} rounds={historyOf(game, seats)} />
          </div>
          <OverActions user={user} control={control} />
        </div>
      </div>
    </main>
  );
}

/**
 * A game kept as abandoned when its last human left: who was at the table,
 * and a way home. It uses no services, as `GameOver` does not.
 */
export function Abandoned({
  snapshot,
  seats,
  user,
  control,
}: {
  snapshot: GameSnapshot;
  seats: readonly Occupant[];
  user: User;
  control: RoomControl;
}) {
  const t = useTranslations("abandoned");
  const tableId = useId();
  const names = seatNames(seats, useNameWords());
  const viewerSeat = snapshot.viewer?.seat ?? Seat.SEAT_UNSPECIFIED;
  const bottom = standingSeat(snapshot);
  const shown: { seat: Seat; name: SeatName; viewer: boolean }[] = [];
  for (let steps = 0; steps < 4; steps++) {
    const seat = seatAfter(bottom, steps);
    const name = names[seat - 1];
    if (name) shown.push({ seat, name, viewer: seat === viewerSeat });
  }

  return (
    <main className={styles.page}>
      <OverHeader
        kicker={t("kicker")}
        title={snapshot.name}
        description={t("description")}
      />
      <div className={styles.parts}>
        {shown.length > 0 && (
          <section className={[styles.card, styles.stats].join(" ")}>
            <h2 className={styles.label} id={tableId}>
              {t("table")}
            </h2>
            <ul className={styles.rows} aria-labelledby={tableId}>
              {shown.map((each) => (
                <li
                  key={each.seat}
                  className={each.viewer ? styles.ownRow : styles.row}
                >
                  <PlayerName seat={each} />
                  {each.name.standsInFor !== undefined && (
                    <StandInLabel name={each.name.standsInFor} />
                  )}
                </li>
              ))}
            </ul>
          </section>
        )}
        <div className={styles.aside}>
          <OverActions user={user} control={control} />
        </div>
      </div>
    </main>
  );
}

/** The card at the head of either page: the game's name under a kicker. */
function OverHeader({
  kicker,
  title,
  description,
  children,
}: {
  kicker: string;
  title: string;
  description: string;
  children?: ReactNode;
}) {
  return (
    <header className={styles.header}>
      <div className={styles.heading}>
        <p className={styles.kicker}>{kicker}</p>
        <h1 className={styles.title}>{title}</h1>
        <p className={styles.muted}>{description}</p>
      </div>
      {children}
    </header>
  );
}

/**
 * Nobody may leave or return to a game that is over, so "Leave" goes home
 * at once. Only an admin may delete it: the server refuses the host.
 */
function OverActions({ user, control }: { user: User; control: RoomControl }) {
  return (
    <div className={tiles.tiles}>
      <LeaveButton control={control} body={null} />
      {user.admin && <DeleteButton control={control} />}
    </div>
  );
}

/** A group named by its visible label. */
function Labelled({
  className,
  label,
  children,
}: {
  className: string | undefined;
  label: string;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <div role="group" aria-labelledby={id} className={className}>
      <span id={id} className={styles.label}>
        {label}
      </span>
      {children}
    </div>
  );
}

/** The trump chosen most often, and who chose the trump most often. */
function Highlights({
  stats,
  seats,
}: {
  stats: GameStats;
  seats: readonly SeatView[];
}) {
  const t = useTranslations("gameOver");
  const format = useFormatter();
  if (stats.rounds === 0) return null;

  const trumps = stats.commonTrumps.map((trump) => trumpSuit(trump));
  const choosers = seats.filter((each) =>
    stats.topChoosers.includes(each.seat),
  );

  return (
    <div className={styles.highlights}>
      {trumps.length > 0 && (
        <Labelled className={styles.tile} label={t("stats.mostCommonTrump")}>
          <span className={styles.symbols} aria-hidden="true">
            {trumps.map((suit) => (
              <span key={suit ?? "none"} data-suit={suit ?? undefined}>
                {suit ? suitSymbol(suit) : "–"}
              </span>
            ))}
          </span>
          <span className={styles.tileValue}>
            {format.list(
              trumps.map((suit) => t("trump", { trump: suit ?? "none" })),
              { type: "conjunction" },
            )}{" "}
            <span className={styles.times}>
              {t("stats.times", { count: stats.commonTrumpCount })}
            </span>
          </span>
        </Labelled>
      )}
      {choosers.length > 0 && (
        <Labelled className={styles.tile} label={t("stats.mostBidWins")}>
          <span className={styles.star} aria-hidden="true">
            ★
          </span>
          <span className={styles.tileValue}>
            <span className={styles.names}>
              {format.list(
                choosers.map((each) => (
                  <PlayerName key={each.seat} seat={each} />
                )),
                { type: "conjunction" },
              )}
            </span>{" "}
            <span className={styles.times}>
              {t("stats.times", { count: stats.topChooserCount })}
            </span>
          </span>
        </Labelled>
      )}
    </div>
  );
}

function PlayerCard({
  view,
  stats,
  rounds,
  winner,
}: {
  view: SeatView;
  stats: SeatStats;
  rounds: number;
  winner: boolean;
}) {
  const t = useTranslations("gameOver.stats");

  return (
    <li className={winner ? styles.winnerCard : styles.playerCard}>
      {winner && <p className={styles.ribbon}>{t("winner")}</p>}
      <div className={styles.playerHead}>
        <p className={styles.playerName}>
          <PlayerName seat={view} />
        </p>
        <p className={styles.score}>{stats.finalScore}</p>
      </div>
      <dl className={styles.figures}>
        <div className={styles.figure}>
          <dt className={styles.label}>{t("bidAccuracy")}</dt>
          <dd>
            <span className={styles.value}>
              {t("percent", { value: stats.accuracyPercent })}
            </span>{" "}
            <span className={styles.fraction}>
              {t("fraction", { made: stats.bidsMade, rounds })}
            </span>
            <span className={styles.bar} aria-hidden="true">
              <span style={{ width: `${String(stats.accuracyPercent)}%` }} />
            </span>
          </dd>
        </div>
        <Figure label={t("roundsWon")} value={stats.roundsWon} />
        <Figure label={t("totalTricks")} value={stats.totalTricks} />
        <Figure label={t("biggestRound")} value={stats.biggestRound} />
      </dl>
    </li>
  );
}

function Figure({ label, value }: { label: string; value: number }) {
  return (
    <div className={styles.figure}>
      <dt className={styles.label}>{label}</dt>
      <dd className={styles.value}>{value}</dd>
    </div>
  );
}
