import type { Transport } from "@connectrpc/connect";
import { RouterProvider, type RouterHistory } from "@tanstack/react-router";
import { useEffect, useSyncExternalStore, type ReactElement } from "react";
import { IntlProvider } from "use-intl";
import { readPublishedBuild } from "../api/build";
import { createApi } from "../api/client";
import { pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { browserClock, type Clock } from "../live/clock";
import { createConnectivity } from "../live/connectivity";
import { createGames } from "../live/games";
import type { LiveDeps } from "../live/liveStream";
import { createLobby } from "../live/lobby";
import { createLiveUser } from "../live/liveUser";
import { createRetried } from "../live/retried";
import { createUpdate } from "../live/update";
import { browserWake, type Wake } from "../live/wake";
import { createSession } from "../session/session";
import { createSettings, pausesOf } from "../settings/settings";
import {
  browserSystemScheme,
  type SystemScheme,
} from "../settings/systemScheme";
import { createToasts } from "../toast/toasts";
import { ToastRegion } from "../toast/ToastRegion";
import { createAppRouter } from "./router";
import { ServicesContext, type Services } from "./services";

export interface AppOptions {
  /** How calls reach the server: the network's, or a test's fake. */
  readonly transport: Transport;
  /** The page's build id; `""` for none, as in development. */
  readonly build: string;
  /** Reads the published page's build id: from the server's page, unless a test gives one. */
  readonly publishedBuild?: () => Promise<string | null>;
  /** Ends the session on the server, within the limit on a request. */
  readonly signOut: (clock: Clock) => Promise<void>;
  /** Ends every session of the person on the server, within the same limit. */
  readonly signOutEverywhere: (clock: Clock) => Promise<void>;
  /** The browser's languages, most preferred first. */
  readonly languages: readonly string[];
  /** Where the address is kept. The browser's, unless a test gives one. */
  readonly history?: RouterHistory;
  /** The connections' time and the calls', the connections' jitter and their wake-ups: the browser's unless a test gives fakes. */
  readonly clock?: Clock;
  readonly random?: () => number;
  readonly wake?: Wake;
  /** Where the copy of the settings is kept: the browser's, unless given. */
  readonly storage?: Storage;
  /** The device's colour scheme: the browser's, unless a test gives a fake. */
  readonly systemScheme?: SystemScheme;
  /** Loads the page afresh: the browser's reload, unless a test gives one. */
  readonly reload?: () => void;
}

/**
 * The whole app, ready to render. The one way it is started: the page hands
 * it the network, and a test hands it the fake server. It asks the server who
 * is signed in once, here, and keeps the user stream open while someone is.
 */
export function createApp(options: AppOptions): ReactElement {
  const clock = options.clock ?? browserClock;
  const api = createApi({
    transport: options.transport,
    build: options.build,
    clock,
    onSignedOut: () => {
      session.signedOut();
    },
    onTooOld: () => {
      session.outdated();
    },
  });
  const live: LiveDeps = {
    clock,
    random: options.random ?? Math.random,
    wake: options.wake ?? browserWake(),
    connectivity: createConnectivity(clock),
    reconnected: () => {
      update.check();
    },
  };
  const toasts = createToasts(clock);
  const settings = createSettings(
    api,
    toasts,
    options.storage ?? browserStorage(),
  );
  const session = createSession(api, live, settings.receive);
  const update = createUpdate({
    own: options.build,
    read: options.publishedBuild ?? (() => readPublishedBuild(clock)),
    wake: live.wake,
    // An outdated page calls the server no more.
    active: () => session.get().status !== "outdated",
  });
  const user = createLiveUser(api, live, (account) => {
    // A message read before signing out changes nothing after it.
    if (session.get().status !== "signedIn") return;
    if (account.user) session.setUser(account.user);
    // Only GetMe's missing settings mean the defaults: a message without
    // them leaves the person's choices as they were.
    if (account.settings) settings.receive(account.settings);
  });
  const services: Services = {
    api,
    session,
    settings,
    systemScheme: options.systemScheme ?? browserSystemScheme(),
    languages: options.languages,
    toasts,
    update,
    clock,
    connectivity: live.connectivity,
    games: createGames(api, toasts, live, () => pausesOf(settings.get())),
    lobby: createLobby(api, live),
    waiting: user,
    retried: createRetried(live),
    signOut: () => options.signOut(clock),
    signOutEverywhere: () => options.signOutEverywhere(clock),
    reload:
      options.reload ??
      (() => {
        location.reload();
      }),
  };

  session.subscribe(() => {
    const status = session.get().status;
    if (status === "signedIn") {
      user.open();
    } else {
      user.close();
    }
    if (status === "signedOut") {
      settings.reset();
    }
  });
  // Light or dark is an attribute on the root that the styles turn into
  // `color-scheme`, which the colours' `light-dark()` follow; with neither,
  // the device's scheme applies. The theme is an attribute on the root that
  // the styles select on; Standard has none.
  const applyLook = () => {
    const { colourScheme, theme } = settings.get();
    const root = document.documentElement;
    if (colourScheme === "system") {
      delete root.dataset.scheme;
    } else {
      root.dataset.scheme = colourScheme;
    }
    if (theme === "standard") {
      delete root.dataset.theme;
    } else {
      root.dataset.theme = theme;
    }
  };
  settings.subscribe(applyLook);
  applyLook();
  void session.load();

  return <App services={services} router={createAppRouter(options.history)} />;
}

/** The browser's storage, or none where reaching it is refused. */
function browserStorage(): Storage | null {
  try {
    return localStorage;
  } catch {
    return null;
  }
}

function App({
  services,
  router,
}: {
  services: Services;
  router: ReturnType<typeof createAppRouter>;
}) {
  // Read here, above the provider of the services.
  const { settings } = services;
  const shown = useSyncExternalStore(settings.subscribe, settings.get);
  const outdated =
    useSyncExternalStore(services.session.subscribe, services.session.get)
      .status === "outdated";
  const locale: Locale =
    shown.locale === "browser" ? pickLocale(services.languages) : shown.locale;
  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  return (
    <ServicesContext value={services}>
      <IntlProvider locale={locale} messages={MESSAGES[locale]}>
        <RouterProvider router={router} />
        {/* A page refused as too old shows its screen and nothing else. */}
        {!outdated && <ToastRegion />}
      </IntlProvider>
    </ServicesContext>
  );
}
