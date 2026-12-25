import { useRef, useState } from "react";
import { useTranslations } from "use-intl";
import { useUser, useWaitingGames } from "../app/services";
import { useFinishedGames } from "../history/useFinishedGames";
import { CreateGameDialog } from "./CreateGameDialog";
import { FinishedPanel } from "./FinishedPanel";
import { GameList } from "./GameList";
import { lobbyStats } from "./lobbyModel";
import { useLobby, useLobbyActions } from "./useLobby";
import { useNow } from "./useNow";
import styles from "./LobbyPage.module.css";

/**
 * The lobby, at `/`: the games the person is in, those they may join and
 * those they may watch, live while the page shows, and their most recent
 * finished games, fetched once as it opens. Nothing is kept when it is
 * left.
 */
export function LobbyPage() {
  const t = useTranslations("lobby");
  const user = useUser();
  const lists = useLobby();
  const finished = useFinishedGames(RECENT_FINISHED);
  const now = useNow();
  const waiting = useWaitingGames();
  const { actions, current, confirming } = useLobbyActions();
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const createButton = useRef<HTMLButtonElement>(null);

  const stats = lists && lobbyStats(lists);
  // No search box until the live lists arrive, whatever else has.
  const any =
    lists !== null &&
    lists.myGames.length +
      lists.gamesToJoin.length +
      lists.gamesToWatch.length +
      (finished.items?.length ?? 0) >
      0;
  const shared = {
    query,
    userId: user.id,
    now,
    waiting,
    current,
    confirming,
    actions,
  };

  return (
    <main className={styles.page}>
      <section className={styles.hero}>
        <header className={styles.intro}>
          <p className={styles.kicker}>{t("hero.kicker")}</p>
          <h1 className={styles.title}>{t("hero.title")}</h1>
          <p className={styles.muted}>{t("hero.description")}</p>
        </header>
        <div className={styles.aside}>
          <div className={styles.stats}>
            <Stat stat="joinable" value={stats?.joinable} />
            <Stat stat="seats" value={stats?.seats} />
            <Stat stat="inProgress" value={stats?.inProgress} />
          </div>
        </div>
        <div className={styles.footer}>
          <button
            ref={createButton}
            type="button"
            className={styles.create}
            onClick={() => {
              setCreating(true);
            }}
          >
            <span aria-hidden="true">➕</span>
            <span>{t("create")}</span>
          </button>
        </div>
      </section>
      {any && (
        <input
          type="search"
          className={styles.search}
          aria-label={t("search.label")}
          placeholder={t("search.placeholder")}
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
          }}
        />
      )}
      <GameList list="mine" games={lists?.myGames ?? null} {...shared} />
      <div className={styles.lower}>
        <GameList
          list="toJoin"
          games={lists?.gamesToJoin ?? null}
          total={lists?.gamesToJoinTotal}
          {...shared}
        />
        <GameList
          list="toWatch"
          games={lists?.gamesToWatch ?? null}
          total={lists?.gamesToWatchTotal}
          {...shared}
        />
      </div>
      <FinishedPanel games={finished.items} query={query} userId={user.id} />
      {creating && (
        <CreateGameDialog
          onClose={() => {
            setCreating(false);
            createButton.current?.focus();
          }}
        />
      )}
    </main>
  );
}

/** The finished games the lobby's panel shows. */
const RECENT_FINISHED = 5;

function Stat({
  stat,
  value,
}: {
  stat: "joinable" | "seats" | "inProgress";
  /** Undefined until the lists arrive. */
  value: number | undefined;
}) {
  const t = useTranslations("lobby.stats");
  return (
    <div className={styles.stat}>
      <p className={styles.statLabel}>{t(`${stat}.label`)}</p>
      <p className={styles.figure}>
        {value === undefined ? "–" : String(value)}
      </p>
      <p className={styles.note}>{t(`${stat}.description`)}</p>
    </div>
  );
}
