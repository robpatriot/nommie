import { Link } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { PlayView } from "../table/PlayView";
import { useDisplayed, useMoves } from "./useGame";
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
  const { displayed, endHold } = useDisplayed(gameId);
  const moves = useMoves(gameId);
  const state = displayed.state;

  switch (state.status) {
    case "loading":
      return <p className={pageStyles.page}>{t("loading")}</p>;
    case "notFound":
      return <Message text="notFound" />;
    case "deleted":
      return <Message text="deleted" />;
    case "ready":
      if (displayed.hold) {
        return (
          <main className={styles.room}>
            <PlayView
              snapshot={state.game}
              hold={displayed.hold}
              onEndHold={endHold}
              pending={moves.pending}
              onMove={moves.send}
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
              />
            </main>
          );
        case "pregame":
          return <Message text="pregame" />;
        case "finished":
          return <Message text="finished" />;
        case "abandoned":
          return <Message text="abandoned" />;
        case undefined:
          // A phase this page does not know, from a server newer than it.
          return <Message text="unknown" />;
      }
  }
}

function Message({
  text,
}: {
  text:
    "notFound" | "deleted" | "pregame" | "finished" | "abandoned" | "unknown";
}) {
  const t = useTranslations("game");

  return (
    <main className={pageStyles.page}>
      <p>{t(text)}</p>
      <Link to="/">{t("home")}</Link>
    </main>
  );
}
