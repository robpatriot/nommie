import {
  Link,
  useLocation,
  useNavigate,
  useRouter,
} from "@tanstack/react-router";
import { useCallback, useEffect } from "react";
import { useTranslations } from "use-intl";
import { useServices, useSettings, useUser } from "../app/services";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Displayed } from "../live/display";
import { PlayView } from "../table/PlayView";
import { parseGameId } from "./gameId";
import { GameOver } from "./GameOver";
import { codeIn, hasCodeParam, withoutCode } from "./invite";
import { LockedGame } from "./LockedGame";
import { MoveAnnouncer } from "./MoveAnnouncer";
import type { RoomControl } from "./RoomButtons";
import { Setup } from "./Setup";
import { TableActions } from "./TableActions";
import { useActions, useDisplayed, useEntry, useMoves } from "./useGame";
import pageStyles from "../app/page.module.css";
import styles from "./GameRoom.module.css";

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
  const navigate = useNavigate();
  const { displayed, endHold } = useDisplayed(gameId);
  const { action, run } = useActions(gameId);
  const { pathname, searchStr } = useLocation();
  const { history } = useRouter();
  const code = codeIn(searchStr);
  const { entry, enter } = useEntry(gameId, code);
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

  // The address keeps no code once it has served, so that it is not copied or
  // tried again. For someone found signed out it stays, and sign-in returns
  // them to it: the sign-in page has taken this one's place by then.
  const served = state.status === "ready" || entry.status === "ended";
  useEffect(() => {
    if (served && hasCodeParam(searchStr)) {
      history.replace(pathname + withoutCode(searchStr));
    }
  }, [served, history, pathname, searchStr]);

  switch (state.status) {
    case "locked":
      // A code from the address is about to be given, or is being given.
      if (
        (entry.status === "idle" && code !== null) ||
        (entry.status === "entering" && entry.offered)
      ) {
        return <p className={pageStyles.page}>{t("loading")}</p>;
      }
      return <LockedGame entry={entry} onEnter={enter} />;
    case "loading":
    case "deleted":
      return <p className={pageStyles.page}>{t("loading")}</p>;
    case "notFound":
      return <Message text="notFound" />;
    case "ready":
      return (
        <>
          <ReadyGame
            game={state.game}
            displayed={displayed}
            endHold={endHold}
            control={control}
          />
          <MoveAnnouncer snapshot={state.game} hold={displayed.hold} />
        </>
      );
  }
}

/** The view a game's phase calls for, or the table while a trick is held. */
function ReadyGame({
  game,
  displayed,
  endHold,
  control,
}: {
  game: GameSnapshot;
  displayed: Displayed;
  endHold: () => void;
  control: RoomControl;
}) {
  const { toasts } = useServices();
  const user = useUser();
  const moves = useMoves(game.gameId);
  const { confirmCardPlay } = useSettings();

  const actions = (
    <TableActions
      snapshot={game}
      user={user}
      control={control}
      notify={toasts.showNotice}
    />
  );
  if (displayed.hold) {
    return (
      <main className={styles.room}>
        <PlayView
          snapshot={game}
          hold={displayed.hold}
          onEndHold={endHold}
          pending={moves.pending}
          onMove={moves.send}
          actions={actions}
          confirm={confirmCardPlay}
        />
      </main>
    );
  }
  switch (game.state.case) {
    case "bidding":
    case "trumpSelection":
    case "playing":
      return (
        <main className={styles.room}>
          <PlayView
            snapshot={game}
            pending={moves.pending}
            onMove={moves.send}
            actions={actions}
            confirm={confirmCardPlay}
          />
        </main>
      );
    case "pregame":
      return (
        <Setup
          snapshot={game}
          pregame={game.state.value}
          user={user}
          control={control}
          notify={toasts.showNotice}
        />
      );
    case "finished": {
      const finished = game.state.value;
      // The server always sends a finished game's progress; without it
      // there is nothing to show.
      if (!finished.game) return <Message text="unknown" />;
      return (
        <GameOver
          snapshot={game}
          game={finished.game}
          winners={finished.winners}
          user={user}
          control={control}
        />
      );
    }
    case undefined:
      // A phase this page does not know, from a server newer than it.
      return <Message text="unknown" />;
  }
}

function Message({ text }: { text: "notFound" | "unknown" }) {
  const t = useTranslations("game");

  return (
    <main className={pageStyles.page}>
      <p>{t(text)}</p>
      <Link to="/">{t("lobby")}</Link>
    </main>
  );
}
