import type { Transport } from "@connectrpc/connect";
import { RouterProvider, type RouterHistory } from "@tanstack/react-router";
import { useEffect, type ReactElement } from "react";
import { IntlProvider } from "use-intl";
import { createApi } from "../api/client";
import { pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { createSession } from "../session/session";
import { createToasts } from "../toast/toasts";
import { ToastRegion } from "../toast/ToastRegion";
import { createAppRouter } from "./router";
import { ServicesContext, type Services } from "./services";

export interface AppOptions {
  /** How calls reach the server: the network's, or a test's fake. */
  readonly transport: Transport;
  /** Ends the session on the server. */
  readonly signOut: () => Promise<void>;
  /** The browser's languages, most preferred first. */
  readonly languages: readonly string[];
  /** Where the address is kept. The browser's, unless a test gives one. */
  readonly history?: RouterHistory;
}

/**
 * The whole app, ready to render. The one way it is started: the page hands
 * it the network, and a test hands it the fake server. It asks the server who
 * is signed in once, here.
 */
export function createApp(options: AppOptions): ReactElement {
  const api = createApi({
    transport: options.transport,
    onSignedOut: () => {
      session.signedOut();
    },
  });
  const session = createSession(api);
  const services: Services = {
    api,
    session,
    toasts: createToasts(),
    signOut: options.signOut,
  };
  void session.load();

  return (
    <App
      services={services}
      router={createAppRouter(options.history)}
      locale={pickLocale(options.languages)}
    />
  );
}

function App({
  services,
  router,
  locale,
}: {
  services: Services;
  router: ReturnType<typeof createAppRouter>;
  locale: Locale;
}) {
  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  return (
    <ServicesContext value={services}>
      <IntlProvider locale={locale} messages={MESSAGES[locale]}>
        <RouterProvider router={router} />
        <ToastRegion />
      </IntlProvider>
    </ServicesContext>
  );
}
