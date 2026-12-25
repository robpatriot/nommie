import { createContext, use, useSyncExternalStore } from "react";
import type { ApiError } from "../api/apiError";
import type { Api } from "../api/client";
import type { User } from "../gen/nommie/v1/user_pb";
import type { Clock } from "../live/clock";
import type { Connectivity, ConnectivityState } from "../live/connectivity";
import type { Games } from "../live/games";
import type { Lobby } from "../live/lobby";
import type { Retried } from "../live/retried";
import type { Update } from "../live/update";
import type { WaitingGames } from "../live/liveUser";
import type { Session, SessionState } from "../session/session";
import type { Change, SettingsStore, Shown } from "../settings/settings";
import type { SystemScheme } from "../settings/systemScheme";
import type { Toast, Toasts } from "../toast/toasts";

/** What every component may reach: one of each, made by `createApp`. */
export interface Services {
  readonly api: Api;
  readonly session: Session;
  /** The person's settings; the defaults while nobody is signed in. */
  readonly settings: SettingsStore;
  /** The colour scheme the device gives. */
  readonly systemScheme: SystemScheme;
  /** The browser's languages, most preferred first. */
  readonly languages: readonly string[];
  readonly toasts: Toasts;
  /** Whether a different page has been published, and a reload is offered. */
  readonly update: Update;
  /** The app's time: the browser's, or a test's fake. */
  readonly clock: Clock;
  readonly connectivity: Connectivity;
  readonly games: Games;
  /** The lobby's lists, while the lobby page holds them. */
  readonly lobby: Lobby;
  /** The games waiting on the signed-in user; empty while nobody is. */
  readonly waiting: WaitingGames;
  /** Makes a call of a paged list until it is answered. */
  readonly retried: Retried;
  readonly signOut: () => Promise<void>;
  /** Ends the person's other sessions; this browser stays signed in. */
  readonly signOutElsewhere: () => Promise<void>;
  /** Loads the page afresh. */
  readonly reload: () => void;
}

export const ServicesContext = createContext<Services | null>(null);

export function useServices(): Services {
  const services = use(ServicesContext);
  if (!services) {
    throw new Error("useServices is used outside createApp");
  }
  return services;
}

export function useSession(): SessionState {
  const { session } = useServices();
  return useSyncExternalStore(session.subscribe, session.get);
}

/**
 * The signed-in user. A page is shown only to someone signed in, so a page
 * may always call this.
 */
export function useUser(): User {
  const state = useSession();
  if (state.status !== "signedIn") {
    throw new Error("useUser is used where nobody is signed in");
  }
  return state.user;
}

export function useToasts(): readonly Toast[] {
  const { toasts } = useServices();
  return useSyncExternalStore(toasts.subscribe, toasts.list);
}

export function useConnectivity(): ConnectivityState {
  const { connectivity } = useServices();
  return useSyncExternalStore(connectivity.subscribe, connectivity.get);
}

/** The ids of the games waiting on the signed-in user, the next first. */
export function useWaitingGames(): readonly bigint[] {
  const { waiting } = useServices();
  return useSyncExternalStore(waiting.subscribe, waiting.get);
}

/** Whether a reload to a different published page is offered. */
export function useUpdate(): boolean {
  const { update } = useServices();
  return useSyncExternalStore(update.subscribe, update.get);
}

/** The setting's last failure to save, until it is next changed. */
export function useSettingFailure(setting: Change["case"]): ApiError | null {
  const { settings } = useServices();
  return (
    useSyncExternalStore(settings.subscribe, settings.failures)[setting] ?? null
  );
}

/** The settings in force. */
export function useSettings(): Shown {
  const { settings } = useServices();
  return useSyncExternalStore(settings.subscribe, settings.get);
}

/** The colour scheme the device gives, kept current. */
export function useSystemScheme(): "light" | "dark" {
  const { systemScheme } = useServices();
  return useSyncExternalStore(systemScheme.subscribe, systemScheme.get);
}
