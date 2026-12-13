import { Link, useNavigate } from "@tanstack/react-router";
import { useCallback, useEffect } from "react";
import { useTranslations } from "use-intl";
import { useServices, useUser } from "../app/services";
import { PlayView } from "../table/PlayView";
import { Abandoned, GameOver } from "./GameOver";
import type { RoomControl } from "./RoomButtons";
import { Setup } from "./Setup";
import { TableActions } from "./TableActions";
import { useActions, useDisplayed, useMoves } from "./useGame";
import pageStyles from "../app/page.module.css";
import styles from "./GameRoom.module.css";

/** The largest game id: ids are 64-bit signed integers. */
const MAX_GAME_ID = 2n ** 63n - 1n;

/** A game id as an address gives it: digits only, above 0, and in range. */
function parseGameId(text: string): bigint | null {
  if (!/^[0-9]+$/.test(text)) return null;
  const id = BigInt(text);
  return id > 0n && id <= MAX_GAME_ID ? id : null;
}

/**
 * The game room, at one address for the game's whole life. It shows the one
 * view the game's phase calls for, so the screen never disagrees with the
 * server about where the game is, except while a completed trick is held on
 * the table: the table is shown then, whatever the phase.
 */
export function GameRoom({ gameId }: { gameId: string }) {
  const id = parseGameId(gameId);
  return id === null ? (
    <Message text="notFound" />
  ) : (
    <OpenGame key={gameId} gameId={id} />
  );
}

function OpenGame({ gameId }: { gameId: bigint }) {
  const t = useTranslations();
  const { toasts } = useServices();
  const user = useUser();
  const navigate = useNavigate();
  const { displayed, endHold } = useDisplayed(gameId);
  const moves = useMoves(gameId);
  const { action, run } = useActions(gameId);
  const state = displayed.state;

  const onHome = useCallback(() => {
    void navigate({ to: "/" });
  }, [navigate]);
  const control: RoomControl = { action, run, onHome };

  // A deleted game sends its viewers home; the games registry raises the
  // notice that says so.
  const deleted = state.status === "deleted";
  useEffect(() => {
    if (deleted) onHome();
  }, [deleted, onHome]);

  switch (state.status) {
    case "loading":
    case "deleted":
      return <p className={pageStyles.page}>{t("loading")}</p>;
    case "notFound":
      return <Message text="notFound" />;
    case "ready": {
      const actions = (
        <TableActions snapshot={state.game} user={user} control={control} />
      );
      if (displayed.hold) {
        return (
          <main className={styles.room}>
            <PlayView
              snapshot={state.game}
              hold={displayed.hold}
              onEndHold={endHold}
              pending={moves.pending}
              onMove={moves.send}
              actions={actions}
            />
          </main>
        );
      }
      switch (state.game.state.case) {
        case "bidding":
        case "trumpSelection":
        case "playing":
          return (
            <main className={styles.room}>
              <PlayView
                snapshot={state.game}
                pending={moves.pending}
                onMove={moves.send}
                actions={actions}
              />
            </main>
          );
        case "pregame":
          return (
            <Setup
              snapshot={state.game}
              pregame={state.game.state.value}
              user={user}
              control={control}
              notify={toasts.showNotice}
            />
          );
        case "finished": {
          const finished = state.game.state.value;
          // The server always sends a finished game's progress; without it
          // there is nothing to show.
          if (!finished.game) return <Message text="unknown" />;
          return (
            <GameOver
              snapshot={state.game}
              game={finished.game}
              winners={finished.winners}
              user={user}
              control={control}
            />
          );
        }
        case "abandoned":
          return (
            <Abandoned
              snapshot={state.game}
              seats={state.game.state.value.seats}
              user={user}
              control={control}
            />
          );
        case undefined:
          // A phase this page does not know, from a server newer than it.
          return <Message text="unknown" />;
      }
    }
  }
}

function Message({ text }: { text: "notFound" | "unknown" }) {
  const t = useTranslations("game");

  return (
    <main className={pageStyles.page}>
      <p>{t(text)}</p>
      <Link to="/">{t("home")}</Link>
    </main>
  );
}
