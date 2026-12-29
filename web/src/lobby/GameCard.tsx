import { timestampMs } from "@bufbuild/protobuf/wkt";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useRef } from "react";
import { useTranslations } from "use-intl";
import { ConfirmDialog } from "../dialog/ConfirmDialog";
import type { LobbyGame } from "../gen/nommie/v1/lobby_pb";
import { PlayerName } from "../table/PlayerName";
import { useNameWords } from "../table/PlayView";
import { seatNames } from "../table/seatNames";
import controls from "../styles/controls.module.css";
import type { LobbyAction, LobbyActions } from "./lobbyActions";
import {
  ageOf,
  cardControls,
  hostSeat,
  occupied,
  SEATS,
  type ListKind,
} from "./lobbyModel";
import styles from "./GameCard.module.css";

/** One game in one of the lobby's lists. */
export function GameCard({
  list,
  game,
  userId,
  now,
  yourTurn,
  current,
  confirming,
  actions,
}: {
  list: ListKind;
  game: LobbyGame;
  userId: bigint;
  /** The app's clock's time, by which the age is worked out. */
  now: number;
  /** The game waits on the person; shown in "My games" only. */
  yourTurn: boolean;
  current: LobbyAction | null;
  confirming: bigint | null;
  actions: LobbyActions;
}) {
  const t = useTranslations("lobby.card");
  const titleId = useId();
  const words = useNameWords();
  const names = seatNames(game.seats, words);
  const seated = occupied(game);
  const host = names[hostSeat(game)] ?? null;
  const shown = cardControls(list, game, userId);
  const turn = list === "mine" && yourTurn;

  return (
    <article
      className={styles.card}
      data-turn={turn || undefined}
      aria-labelledby={titleId}
    >
      <div className={styles.top}>
        <div className={styles.heading}>
          <p className={styles.kicker}>
            {t("game", { id: String(game.gameId) })}
          </p>
          <h3 className={styles.title} id={titleId}>
            {game.name}
          </h3>
        </div>
        <div className={styles.labels}>
          {turn && <span className={styles.turn}>{t("yourTurn")}</span>}
          {game.locked && <span className={styles.badge}>{t("locked")}</span>}
          <span className={styles.badge} data-started={game.started}>
            {game.started ? t("inProgress") : t("notStarted")}
          </span>
        </div>
      </div>
      <dl className={styles.tiles}>
        <div className={styles.tile}>
          <dt>{t("players")}</dt>
          <dd>{t("playerCount", { n: String(seated) })}</dd>
        </div>
        <div className={styles.tile}>
          <dt>{t("seatsOpen")}</dt>
          <dd>{String(SEATS - seated)}</dd>
        </div>
        <div className={styles.tile}>
          <dt>{t("host")}</dt>
          <dd>
            {host === null ? (
              "–"
            ) : (
              <PlayerName
                seat={{
                  name: host,
                  viewer: game.hostUserId === userId,
                }}
              />
            )}
          </dd>
        </div>
        <div className={styles.tile}>
          <dt>{t("created")}</dt>
          <dd>
            <Created game={game} now={now} />
          </dd>
        </div>
      </dl>
      <ol className={styles.seats}>
        {names.map((name, index) => {
          const kind = game.seats[index]?.kind;
          return (
            <li key={index}>
              {name ? (
                <PlayerName
                  seat={{
                    name,
                    viewer:
                      kind?.case === "human" && kind.value.userId === userId,
                  }}
                />
              ) : (
                <span className={styles.free}>{t("freeSeat")}</span>
              )}
            </li>
          );
        })}
      </ol>
      {shown.aiSeat && <p className={styles.note}>{t("aiSeat")}</p>}
      <Controls
        game={game}
        enter={shown.enter}
        watch={shown.watch}
        canDelete={shown.delete}
        current={current}
        confirming={confirming}
        actions={actions}
      />
    </article>
  );
}

function Created({ game, now }: { game: LobbyGame; now: number }) {
  const t = useTranslations("lobby.time");
  if (!game.createdAt) return "–";
  const created = timestampMs(game.createdAt);
  const age = ageOf(created, now);
  return (
    <time dateTime={new Date(created).toISOString()}>
      {age.unit === "justNow"
        ? t("justNow")
        : t(age.unit, { n: String(age.n) })}
    </time>
  );
}

function Controls({
  game,
  enter,
  watch,
  canDelete,
  current,
  confirming,
  actions,
}: {
  game: LobbyGame;
  enter: "goTo" | "rejoin" | "join" | null;
  watch: boolean;
  canDelete: boolean;
  current: LobbyAction | null;
  confirming: bigint | null;
  actions: LobbyActions;
}) {
  const t = useTranslations("lobby.actions");
  const room = useTranslations("room.delete");
  const navigate = useNavigate();
  const deleteButton = useRef<HTMLButtonElement>(null);
  const asking = confirming === game.gameId;
  // A card that goes while its dialog is open, its game having left the
  // list, cancels the deletion: otherwise nothing would end it, and every
  // other Delete would wait on it.
  useEffect(() => {
    if (!asking) return;
    return () => {
      actions.cancelDelete();
    };
  }, [asking, actions]);
  const gameId = String(game.gameId);
  const busy = current !== null;
  const mine = current?.gameId === game.gameId ? current.kind : null;

  const go = async (entered: Promise<boolean>) => {
    if (await entered) {
      await navigate({ to: "/games/$gameId", params: { gameId } });
    }
  };

  return (
    <div className={styles.controls}>
      {enter === "goTo" && (
        <Link
          to="/games/$gameId"
          params={{ gameId }}
          className={controls.button}
        >
          {t("goToGame")}
        </Link>
      )}
      {enter === "rejoin" && (
        <button
          type="button"
          className={controls.button}
          disabled={busy}
          onClick={() => void go(actions.rejoin(game.gameId, game.name))}
        >
          {mine === "rejoin" ? t("rejoining") : t("rejoin")}
        </button>
      )}
      {enter === "join" && (
        <button
          type="button"
          className={controls.button}
          disabled={busy}
          onClick={() => void go(actions.join(game.gameId, game.name))}
        >
          {mine === "join" ? t("joining") : t("join")}
        </button>
      )}
      {watch && (
        <Link
          to="/games/$gameId"
          params={{ gameId }}
          className={controls.quiet}
        >
          {t("watch")}
        </Link>
      )}
      {canDelete && (
        <button
          ref={deleteButton}
          type="button"
          className={styles.delete}
          disabled={busy}
          onClick={() => {
            actions.prepareDelete(game.gameId, game.name);
          }}
        >
          {mine === "delete" ? t("deleting") : t("delete")}
        </button>
      )}
      {asking && (
        <ConfirmDialog
          title={room("title")}
          body={room("body")}
          confirm={room("confirm")}
          cancel={room("cancel")}
          busy={false}
          danger
          opener={deleteButton}
          onConfirm={() => void actions.confirmDelete()}
          onCancel={() => {
            actions.cancelDelete();
          }}
        />
      )}
    </div>
  );
}
