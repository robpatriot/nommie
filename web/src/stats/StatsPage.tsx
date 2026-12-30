import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useId, useState, type ReactNode } from "react";
import { useFormatter, useLocale, useTranslations } from "use-intl";
import { useServices, useUser } from "../app/services";
import { Trump } from "../gen/nommie/v1/game_pb";
import type {
  AiPlayerStats,
  GetStatsResponse,
  StatsCharacters,
  StatsLeaderboard,
  StatsRecord,
  StatsRecords,
  Tally,
  TrumpStats,
} from "../gen/nommie/v1/stats_pb";
import { formatVersion } from "../table/AiLabel";
import { trumpSuit } from "../table/cards";
import { suitSymbol } from "../table/PlayingCard";
import {
  bidRows,
  meanOf,
  percentOf,
  tenthsOf,
  type Compared,
} from "./statsModel";
import styles from "./StatsPage.module.css";

/**
 * Facts drawn from every finished game, at `/stats`: totals, how the game
 * plays out, records, who stands out for how they play, how the AI players do
 * and a short leaderboard. Where a figure is about how people play, everyone
 * else's is beside the person's own. Fetched each time
 * the page opens, and asked again after a failure until answered.
 */
export function StatsPage() {
  const { api, retried } = useServices();
  const user = useUser();
  const [stats, setStats] = useState<GetStatsResponse | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    void retried(
      (signal) => api.stats.getStats({}, { signal }),
      controller.signal,
    ).then((answer) => {
      if (!answer || controller.signal.aborted) return;
      setStats(answer);
    });
    return () => {
      controller.abort();
    };
  }, [api, retried]);

  return <StatsView stats={stats} userId={user.id} />;
}

/** The page itself, which uses no services, so the gallery can show it. */
export function StatsView({
  stats,
  userId,
}: {
  /** Null until the server answers. */
  stats: GetStatsResponse | null;
  userId: bigint;
}) {
  const t = useTranslations();
  const played = stats !== null && stats.games > 0;

  return (
    <main className={styles.page}>
      <div className={styles.hero}>
        <header className={styles.intro}>
          <p className={styles.kicker}>{t("stats.kicker")}</p>
          <h1 className={styles.title}>{t("stats.title")}</h1>
          <p className={styles.muted}>{t("stats.description")}</p>
        </header>
        {played && (
          <div className={styles.aside}>
            <div className={styles.totals}>
              <Total total="games" value={stats.games} />
              <Total total="rounds" value={stats.rounds} />
              <Total total="tricks" value={stats.tricks} />
            </div>
          </div>
        )}
      </div>
      {stats === null && <p className={styles.message}>{t("loading")}</p>}
      {stats !== null && !played && (
        <p className={styles.empty}>{t("stats.empty")}</p>
      )}
      {played && (
        <>
          <Play stats={stats} />
          {stats.records && <Records records={stats.records} userId={userId} />}
          {stats.leaderboard && (
            <Characters
              characters={stats.characters}
              gamesNeeded={stats.leaderboard.gamesNeeded}
              userId={userId}
            />
          )}
          <AiPlayers players={stats.aiPlayers} />
          {stats.leaderboard && (
            <Leaderboard board={stats.leaderboard} userId={userId} />
          )}
        </>
      )}
    </main>
  );
}

function Total({
  total,
  value,
}: {
  total: "games" | "rounds" | "tricks";
  value: number;
}) {
  const t = useTranslations("stats.totals");
  const format = useFormatter();
  return (
    <div className={styles.total}>
      <p className={styles.totalLabel}>{t(`${total}.label`)}</p>
      <p className={styles.totalFigure}>{format.number(value)}</p>
      <p className={styles.note}>{t(`${total}.description`)}</p>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = useId();
  return (
    <section className={styles.card} aria-labelledby={id}>
      <h2 className={styles.label} id={id}>
        {title}
      </h2>
      {children}
    </section>
  );
}

/** A labelled tile with a symbol, which says nothing the words do not. */
function Tile({
  symbol,
  star = false,
  label,
  children,
}: {
  symbol: string;
  star?: boolean;
  label: string;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <div role="group" aria-labelledby={id} className={styles.tile}>
      <span className={star ? styles.star : styles.symbol} aria-hidden="true">
        {symbol}
      </span>
      <span id={id} className={styles.label}>
        {label}
      </span>
      <span className={styles.tileValue}>{children}</span>
    </div>
  );
}

/** What stands in place of a figure from too few instances. */
function NotEnough() {
  const t = useTranslations("stats");
  return <span className={styles.notEnough}>{t("notEnough")}</span>;
}

function Percent({ tally }: { tally: Tally | undefined }) {
  const t = useTranslations("stats");
  const value = percentOf(tally);
  return value === null ? <NotEnough /> : <>{t("percent", { value })}</>;
}

function Whole({ value }: { value: number | null }) {
  return value === null ? <NotEnough /> : <>{value}</>;
}

/** A percentage, how many it is of where `counted`, and its bar. */
function Share({
  tally,
  counted = false,
}: {
  tally: Tally | undefined;
  /** The person's own figure. */
  counted?: boolean;
}) {
  const t = useTranslations("stats");
  const value = percentOf(tally);
  if (tally === undefined || value === null) return <NotEnough />;
  return (
    <>
      <span className={styles.value}>{t("percent", { value })}</span>
      {counted && (
        <>
          {" "}
          <span className={styles.fraction}>
            {t("of", { count: tally.of })}
          </span>
        </>
      )}
      <span
        className={counted ? styles.bar : styles.othersBar}
        aria-hidden="true"
      >
        <span style={{ width: `${String(value)}%` }} />
      </span>
    </>
  );
}

interface Row {
  readonly key: string | number;
  readonly head: ReactNode;
  readonly figure: Compared | undefined;
}

/** Everyone else's figures beside the person's, a row for each thing. */
function ComparedTable({
  labelledBy,
  what,
  rows,
}: {
  labelledBy: string;
  /** What the rows are of: the heading of their column. */
  what: string;
  rows: readonly Row[];
}) {
  const t = useTranslations("stats");
  return (
    <table className={styles.table} aria-labelledby={labelledBy}>
      <thead>
        <tr>
          <th scope="col">{what}</th>
          <th scope="col">{t("everyoneElse")}</th>
          <th scope="col">{t("you")}</th>
        </tr>
      </thead>
      <tbody>
        {rows.map((row) => (
          <tr key={row.key}>
            <th scope="row">{row.head}</th>
            <td>
              <Share tally={row.figure?.others} />
            </td>
            <td>
              <Share tally={row.figure?.caller} counted />
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function TitledTable({
  title,
  what,
  rows,
}: {
  title: string;
  what: string;
  rows: readonly Row[];
}) {
  const id = useId();
  return (
    <div className={styles.titled}>
      <h3 id={id}>{title}</h3>
      <ComparedTable labelledBy={id} what={what} rows={rows} />
    </div>
  );
}

/** The order the trumps are listed in, as the finished game lists them. */
const TRUMPS = [
  Trump.SPADES,
  Trump.HEARTS,
  Trump.CLUBS,
  Trump.DIAMONDS,
  Trump.NONE,
] as const;

function Play({ stats }: { stats: GetStatsResponse }) {
  const t = useTranslations("stats");
  const counted = stats.bidsMade?.caller;

  const trumpRows = (figure: (trump: TrumpStats) => Compared | undefined) =>
    TRUMPS.map((trump) => {
      const found = stats.trumps.find((each) => each.trump === trump);
      return {
        key: trump,
        head: <TrumpName trump={trump} />,
        figure: found && figure(found),
      };
    });

  return (
    <Section title={t("play.title")}>
      <p className={styles.muted}>{t("play.note")}</p>
      <div className={styles.tiles}>
        <Tile symbol="🎯" label={t("play.bidsMade")}>
          <span className={styles.part}>
            <span className={styles.quiet}>{t("everyoneElse")}</span>{" "}
            <Percent tally={stats.bidsMade?.others} />
          </span>{" "}
          <span className={styles.part}>
            <span className={styles.quiet}>{t("you")}</span>{" "}
            <Percent tally={counted} />
            {counted && percentOf(counted) !== null && (
              <span className={styles.quiet}>
                {" "}
                {t("of", { count: counted.of })}
              </span>
            )}
          </span>
        </Tile>
        <Tile symbol="🏆" label={t("play.winningScore")}>
          <Whole value={meanOf(stats.winningScore)} />
        </Tile>
        <Tile symbol="🏁" label={t("play.halfway")}>
          <Percent tally={stats.halfwayLeader} />
          {percentOf(stats.halfwayLeader) !== null && (
            <span className={styles.quiet}> {t("play.goOnToWin")}</span>
          )}
        </Tile>
      </div>
      <div className={styles.columns}>
        <div className={styles.stack}>
          <TitledTable
            title={t("play.byBid")}
            what={t("play.bid")}
            rows={bidRows(stats.byBid).map((row) => ({
              key: row.bid,
              head: row.orMore ? t("play.orMore", { bid: row.bid }) : row.bid,
              figure: row.made,
            }))}
          />
          <TitledTable
            title={t("play.biddingLast")}
            what={t("play.seat")}
            rows={[
              { key: "dealer", head: t("play.dealer"), figure: stats.dealer },
              {
                key: "others",
                head: t("play.otherSeats"),
                figure: stats.notDealer,
              },
            ]}
          />
        </div>
        <TitledTable
          title={t("play.byHandSize")}
          what={t("play.cards")}
          rows={stats.byHandSize.map((size) => ({
            key: size.cards,
            head: size.cards,
            figure: size.made,
          }))}
        />
        <TitledTable
          title={t("play.trumpsChosen")}
          what={t("play.trump")}
          rows={trumpRows((trump) => trump.chosen)}
        />
        <TitledTable
          title={t("play.madeAfterChoosing")}
          what={t("play.trump")}
          rows={trumpRows((trump) => trump.made)}
        />
      </div>
    </Section>
  );
}

function TrumpName({ trump }: { trump: Trump }) {
  const t = useTranslations("gameOver");
  const suit = trumpSuit(trump);
  return (
    <span className={styles.trump}>
      <span aria-hidden="true" data-suit={suit ?? undefined}>
        {suit ? suitSymbol(suit) : "–"}
      </span>
      <span>{t("trump", { trump: suit ?? "none" })}</span>
    </span>
  );
}

/** What each record's value counts. */
const RECORDS = [
  { record: "highestScore", unit: "points" },
  { record: "longestRun", unit: "bids" },
  { record: "highestBid", unit: null },
  { record: "biggestWin", unit: "points" },
  { record: "biggestComeback", unit: "points" },
] as const;

/** The records somebody holds, or nothing where nobody holds one. */
function Records({
  records,
  userId,
}: {
  records: StatsRecords;
  userId: bigint;
}) {
  const t = useTranslations("stats.records");
  const held = RECORDS.flatMap(({ record, unit }) => {
    const found = records[record];
    return found ? [{ record, unit, found }] : [];
  });
  if (held.length === 0) return null;

  return (
    <Section title={t("title")}>
      <div className={styles.tiles}>
        {held.map(({ record, unit, found }) => (
          <Tile key={record} symbol="★" star label={t(record)}>
            {unit === null ? found.value : t(unit, { value: found.value })}{" "}
            <Holder record={found} you={found.userId === userId} />
          </Tile>
        ))}
      </div>
    </Section>
  );
}

function Holder({ record, you }: { record: StatsRecord; you: boolean }) {
  const t = useTranslations("stats");
  const locale = useLocale();
  const name = you ? t("you") : record.displayName;
  const ended = record.endedAt && timestampDate(record.endedAt);
  return (
    <span className={styles.quiet}>
      {ended
        ? t.rich("records.holder", {
            name,
            date: new Intl.DateTimeFormat(locale, {
              dateStyle: "medium",
            }).format(ended),
            time: (chunks) => (
              <time dateTime={ended.toISOString()}>{chunks}</time>
            ),
          })
        : name}
    </span>
  );
}

/** What each character's share is of, and its symbol. */
const CHARACTERS = [
  { character: "boldest", share: "bids", symbol: "🦁" },
  { character: "mostCautious", share: "bids", symbol: "🐢" },
  { character: "zeroSpecialist", share: "zeros", symbol: "🥚" },
  { character: "trumpDevotee", share: "trump", symbol: "💘" },
] as const;

/**
 * Who stands out for how they play, or what it takes for anyone to. Nothing
 * where people could but nobody does.
 */
function Characters({
  characters,
  gamesNeeded,
  userId,
}: {
  /** Unset until enough people have finished enough games. */
  characters: StatsCharacters | undefined;
  gamesNeeded: number;
  userId: bigint;
}) {
  const t = useTranslations("stats");
  if (!characters) {
    return (
      <Section title={t("characters.title")}>
        <p className={styles.muted}>
          {t("characters.waiting", { games: gamesNeeded })}
        </p>
      </Section>
    );
  }
  const held = CHARACTERS.flatMap(({ character, share, symbol }) => {
    const found = characters[character];
    const value = percentOf(found?.share);
    return found && value !== null
      ? [{ character, share, symbol, found, value }]
      : [];
  });
  if (held.length === 0) return null;

  return (
    <Section title={t("characters.title")}>
      <div className={styles.tiles}>
        {held.map(({ character, share, symbol, found, value }) => (
          <Tile
            key={character}
            symbol={symbol}
            label={t(`characters.${character}`)}
          >
            {share === "trump" && <TrumpName trump={found.trump} />}
            {t(`characters.${share}`, { value })}{" "}
            <span className={styles.holder}>
              {found.userId === userId ? t("you") : found.displayName}
            </span>
          </Tile>
        ))}
      </div>
    </Section>
  );
}

function AiPlayers({ players }: { players: readonly AiPlayerStats[] }) {
  const t = useTranslations("stats.ai");
  return (
    <Section title={t("title")}>
      <ul className={styles.players}>
        {players.map((player) => (
          <AiCard key={player.personality} player={player} />
        ))}
      </ul>
    </Section>
  );
}

/** How often hosts pick one AI player, how it does and how people fare. */
function AiCard({ player }: { player: AiPlayerStats }) {
  const t = useTranslations("stats.ai");
  const id = useId();
  const figures = [
    {
      label: t("score"),
      value: <Whole value={meanOf(player.score)} />,
    },
    { label: t("won"), value: <Percent tally={player.won} /> },
    { label: t("bidsMade"), value: <Percent tally={player.bidsMade} /> },
  ];

  return (
    <li className={styles.playerCard}>
      <div className={styles.playerHead}>
        <h3 className={styles.playerName} id={id}>
          {player.name}{" "}
          <span className={styles.quiet}>{formatVersion(player.version)}</span>
        </h3>
        <p>
          <span className={styles.score}>
            <Percent tally={player.picked} />
          </span>{" "}
          {percentOf(player.picked) !== null && (
            <span className={styles.note}>{t("picked")}</span>
          )}
        </p>
      </div>
      <dl className={styles.figures}>
        {figures.map((figure) => (
          <div key={figure.label} className={styles.figure}>
            <dt className={styles.label}>{figure.label}</dt>
            <dd className={styles.value}>{figure.value}</dd>
          </div>
        ))}
      </dl>
      <ComparedTable
        labelledBy={id}
        what={t("result")}
        rows={[{ key: "beaten", head: t("beaten"), figure: player.beaten }]}
      />
    </li>
  );
}

/** The first places by average score, and how far the person is from one. */
function Leaderboard({
  board,
  userId,
}: {
  board: StatsLeaderboard;
  userId: bigint;
}) {
  const t = useTranslations("stats.leaderboard");
  const missing = board.gamesNeeded - board.callerGames;
  return (
    <Section title={t("title")}>
      <p className={styles.muted}>{t("note", { games: board.gamesNeeded })}</p>
      {board.places.length > 0 ? (
        <Places board={board} userId={userId} />
      ) : (
        <p>{t("empty", { games: board.gamesNeeded })}</p>
      )}
      {missing > 0 && <p>{t("more", { count: missing })}</p>}
    </Section>
  );
}

function Places({
  board,
  userId,
}: {
  board: StatsLeaderboard;
  userId: bigint;
}) {
  const t = useTranslations("stats");
  const format = useFormatter();
  return (
    <table className={styles.places} aria-label={t("leaderboard.title")}>
      <thead>
        <tr>
          <th scope="col">{t("leaderboard.position")}</th>
          <th scope="col">{t("leaderboard.player")}</th>
          <th scope="col">{t("leaderboard.score")}</th>
          <th scope="col">{t("leaderboard.won")}</th>
        </tr>
      </thead>
      <tbody>
        {board.places.map((place) => {
          const you = place.userId === userId;
          const score = tenthsOf(place.score);
          return (
            <tr
              key={String(place.userId)}
              className={you ? styles.yours : undefined}
            >
              <td>{place.position}</td>
              <th scope="row">{you ? t("you") : place.displayName}</th>
              <td>
                {score !== null &&
                  format.number(score, { minimumFractionDigits: 1 })}
              </td>
              <td>
                {place.won &&
                  t("leaderboard.wins", {
                    count: place.won.count,
                    games: place.won.of,
                  })}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
