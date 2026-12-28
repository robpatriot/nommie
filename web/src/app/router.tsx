import {
  createRootRoute,
  createRoute,
  createRouter,
  redirect,
  type RouterHistory,
} from "@tanstack/react-router";
import { AdminPage } from "../admin/AdminPage";
import { AuditPage } from "../admin/AuditPage";
import { DeploysPage } from "../admin/DeploysPage";
import { UsersPage } from "../admin/UsersPage";
import { GameRoom } from "../game/GameRoom";
import { GuidePage } from "../guide/GuidePage";
import { HistoryPage } from "../history/HistoryPage";
import { LobbyPage } from "../lobby/LobbyPage";
import { NotFoundPage } from "../pages/NotFoundPage";
import { SettingsPage } from "../settings/SettingsPage";
import { StatsPage } from "../stats/StatsPage";
import { Crashed } from "./Crashed";
import { Root } from "./Root";
import { useServices } from "./services";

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

const historyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/history",
  component: HistoryPage,
});

const statsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/stats",
  component: StatsPage,
});

const guideRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/guide",
  component: GuidePage,
});

// Flat routes rather than a layout route with children: an unknown address
// under a layout route would show its not-found page inside the tabs.
const adminRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/admin",
  beforeLoad: () => {
    // The router's redirect is thrown, and is not an Error.
    // eslint-disable-next-line @typescript-eslint/only-throw-error
    throw redirect({ to: "/admin/users", replace: true });
  },
});

const adminUsersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/admin/users",
  component: function AdminUsers() {
    return (
      <AdminPage section="users">
        <UsersPage />
      </AdminPage>
    );
  },
});

const adminAuditRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/admin/audit",
  component: function AdminAudit() {
    return (
      <AdminPage section="audit">
        <AuditPage />
      </AdminPage>
    );
  },
});

const adminDeploysRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/admin/deploys",
  component: function AdminDeploys() {
    return (
      <AdminPage section="deploys">
        <DeploysPage />
      </AdminPage>
    );
  },
});

const routeTree = rootRoute.addChildren([
  lobbyRoute,
  gameRoute,
  settingsRoute,
  historyRoute,
  statsRoute,
  guideRoute,
  adminRoute,
  adminUsersRoute,
  adminAuditRoute,
  adminDeploysRoute,
]);

/** The app's pages. Without a history, it follows the browser's address. */
export function createAppRouter(history?: RouterHistory) {
  return createRouter({
    routeTree,
    history,
    // Every route has its own boundary, the root's included, so a page that
    // crashes leaves the header, and moving to another page clears it.
    defaultErrorComponent: function CrashedPage() {
      const { reload } = useServices();
      return <Crashed onReload={reload} />;
    },
  });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}
