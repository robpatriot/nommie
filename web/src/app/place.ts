import { useRouterState } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { parseGameId } from "../game/gameId";

/** Where the address leads: a page's name in the person's language. */
export interface Place {
  readonly name: string;
  /** A page below the lobby, which the header's trail names. */
  readonly inTrail: boolean;
}

const GAME = /^\/games\/([^/]+)$/;

/**
 * The page on screen, by its address alone, so that it is known before the
 * page has loaded anything. The header's trail, the window's title and what
 * a screen reader hears on moving to the page all take its name from here.
 *
 * The router's matches are not asked: they change a moment before its
 * address does, and hold the nearest page for an address below it that
 * leads nowhere.
 */
export function usePlace(): Place {
  const t = useTranslations();
  const address = useRouterState({
    // The router takes capitals and a slash at the end for the same address.
    select: (state) =>
      (state.resolvedLocation ?? state.location).pathname
        .toLowerCase()
        .replace(/(.)\/$/, "$1"),
  });
  const below = (name: string): Place => ({ name, inTrail: true });

  const gameId = GAME.exec(address)?.[1];
  const game = gameId === undefined ? null : parseGameId(gameId);
  if (game !== null) return below(t("header.trail.game", { id: String(game) }));
  switch (address) {
    case "/":
      return { name: t("header.brand.lobby"), inTrail: false };
    case "/settings":
      return below(t("header.settings"));
    case "/history":
      return below(t("header.history"));
    case "/stats":
      return below(t("header.stats"));
    case "/guide":
      return below(t("header.brand.guide"));
    // The first is only passed through, on the way to the second.
    case "/admin":
    case "/admin/users":
    case "/admin/audit":
    case "/admin/deploys":
      return below(t("header.brand.admin"));
    default:
      return { name: t("notFound.title"), inTrail: false };
  }
}
