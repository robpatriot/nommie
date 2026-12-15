import {
  createRootRoute,
  createRoute,
  createRouter,
  type RouterHistory,
} from "@tanstack/react-router";
import { GameRoom } from "../game/GameRoom";
import { LobbyPage } from "../lobby/LobbyPage";
import { NotFoundPage } from "../pages/NotFoundPage";
import { SettingsPage } from "../settings/SettingsPage";
import { Root } from "./Root";

const rootRoute = createRootRoute({
  component: Root,
  notFoundComponent: NotFoundPage,
});

const lobbyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/",
  component: LobbyPage,
});

const gameRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/games/$gameId",
  component: function GamePage() {
    const { gameId } = gameRoute.useParams();
    return <GameRoom gameId={gameId} />;
  },
});

const settingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/settings",
  component: SettingsPage,
});

const routeTree = rootRoute.addChildren([lobbyRoute, gameRoute, settingsRoute]);

/** The app's pages. Without a history, it follows the browser's address. */
export function createAppRouter(history?: RouterHistory) {
  return createRouter({ routeTree, history });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}
