import { Code, ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/apiError";
import { SIGN_IN_PATH } from "../api/auth";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { LOCALES } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import {
  aUser,
  createFakeServer,
  serverError,
  type FakeServer,
} from "../test/fakeServer";
import { renderApp, t } from "../test/renderApp";

const TRACE_ID = "fedcba9876543210fedcba9876543210";

afterEach(() => {
  Reflect.deleteProperty(navigator, "clipboard");
});

function signedInServer(displayName = "Ada") {
  return createFakeServer({
    user: { getMe: () => ({ user: aUser({ displayName }) }) },
  });
}

function signedOutServer() {
  return createFakeServer({
    user: {
      getMe: () => {
        throw serverError(ErrorCode.UNAUTHENTICATED);
      },
    },
  });
}

function failingServer(error: ConnectError) {
  return createFakeServer({
    user: {
      getMe: () => {
        throw error;
      },
    },
  });
}

function getMeCalls(server: FakeServer): number {
  return server.received.filter((call) => call.procedure.endsWith("/GetMe"))
    .length;
}

/**
 * Makes the first `failures` calls through the server's transport fail as
 * though no answer arrived, by turning `offline` on for them only. Returns
 * a counter of the calls that reached the transport.
 */
function offlineFor(server: FakeServer, failures: number) {
  let calls = 0;
  Object.defineProperty(server, "offline", {
    get() {
      calls++;
      return calls <= failures;
    },
    set() {
      // A test of this helper sets nothing.
    },
  });
  return { calls: () => calls };
}

function signInLink() {
  return screen.getByRole("link", { name: t("signIn.button") });
}

function returnTo(): string | null {
  const href = signInLink().getAttribute("href") ?? "";
  const url = new URL(href, "http://localhost");
  expect(url.pathname).toBe(SIGN_IN_PATH);
  return url.searchParams.get("return_to");
}

describe("signed in", () => {
  it("welcomes the person by display name", async () => {
    renderApp({ server: signedInServer("Grace") });
    expect(
      await screen.findByText(t("home.welcome", { name: "Grace" })),
    ).toBeTruthy();
  });

  it("shows the header with the app's name, the person's name and sign-out", async () => {
    renderApp({ server: signedInServer("Grace") });
    await screen.findByText(t("home.welcome", { name: "Grace" }));
    const brand = screen.getByRole("link", { name: t("app.name") });
    expect(brand.getAttribute("href")).toBe("/");
    expect(screen.getByText("Grace")).toBeTruthy();
    expect(
      screen.getByRole("button", { name: t("header.signOut") }),
    ).toBeTruthy();
  });

  it("shows a loading line until the user is read", async () => {
    const server = createFakeServer({
      user: { getMe: () => new Promise(() => undefined) },
    });
    renderApp({ server });
    expect(await screen.findByText(t("loading"))).toBeTruthy();
  });

  it("does not show sign-in", async () => {
    renderApp({ server: signedInServer() });
    await screen.findByText(t("home.welcome", { name: "Ada" }));
    expect(screen.queryByRole("link", { name: t("signIn.button") })).toBeNull();
  });
});

describe("signed out", () => {
  it("shows sign-in in place of the page, at the same address", async () => {
    const { history } = renderApp({
      server: signedOutServer(),
      path: "/somewhere?x=1",
    });
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
    expect(screen.getByRole("heading", { name: t("app.name") })).toBeTruthy();
    expect(history.location.pathname).toBe("/somewhere");
    expect(history.location.search).toBe("?x=1");
    expect(
      screen.queryByRole("button", { name: t("header.signOut") }),
    ).toBeNull();
  });

  it("shows sign-in at the home address", async () => {
    renderApp({ server: signedOutServer(), path: "/" });
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
  });

  it.each([
    ["/", "/"],
    ["/somewhere", "/somewhere"],
    ["/a/b/c", "/a/b/c"],
    ["/?x=1", "/?x=1"],
    ["/?a=1&b=2", "/?a=1&b=2"],
    ["/somewhere?x=1", "/somewhere?x=1"],
    ["/?sign_in_error=cancelled", "/"],
    ["/?sign_in_error=bogus", "/"],
    ["/?x=1&sign_in_error=failed", "/?x=1"],
    ["/?sign_in_error=failed&x=1", "/?x=1"],
    ["/somewhere?sign_in_error=restricted&y=2", "/somewhere?y=2"],
  ])("links to sign in at %s, returning to %s", async (path, expected) => {
    renderApp({ server: signedOutServer(), path });
    await screen.findByText(t("signIn.prompt"));
    expect(returnTo()).toBe(expected);
  });

  it("encodes a return address so that it reads back whole", async () => {
    renderApp({ server: signedOutServer(), path: "/?q=a%26b%3Dc" });
    await screen.findByText(t("signIn.prompt"));
    expect(returnTo()).toBe("/?q=a%26b%3Dc");
  });

  const reasons = {
    cancelled: t("signIn.failed.cancelled"),
    restricted: t("signIn.failed.restricted"),
    unverified: t("signIn.failed.unverified"),
    failed: t("signIn.failed.failed"),
  };

  it.each(Object.entries(reasons))(
    "explains sign_in_error=%s",
    async (reason, message) => {
      renderApp({
        server: signedOutServer(),
        path: `/?sign_in_error=${reason}`,
      });
      const alert = await screen.findByRole("alert");
      expect(alert.textContent).toBe(message);
    },
  );

  it("shows an unknown sign_in_error reason as failed", async () => {
    renderApp({
      server: signedOutServer(),
      path: "/?sign_in_error=something_else",
    });
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(reasons.failed);
  });

  it("shows no failure message without sign_in_error", async () => {
    renderApp({ server: signedOutServer(), path: "/?x=1" });
    await screen.findByText(t("signIn.prompt"));
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("reading the user", () => {
  it("reads the user once at start", async () => {
    const server = signedInServer();
    renderApp({ server });
    await screen.findByText(t("home.welcome", { name: "Ada" }));
    expect(getMeCalls(server)).toBe(1);
  });

  it("reads the user once at start when signed out", async () => {
    const server = signedOutServer();
    renderApp({ server });
    await screen.findByText(t("signIn.prompt"));
    expect(getMeCalls(server)).toBe(1);
  });

  it("retries once after a network failure and shows the page if it works", async () => {
    const server = signedInServer();
    const counter = offlineFor(server, 1);
    renderApp({ server });
    expect(
      await screen.findByText(t("home.welcome", { name: "Ada" })),
    ).toBeTruthy();
    expect(counter.calls()).toBe(2);
  });

  it("retries a network failure only once, then shows the start failure", async () => {
    const server = signedInServer();
    const counter = offlineFor(server, 100);
    renderApp({ server });
    expect(await screen.findByText(t("startFailed.title"))).toBeTruthy();
    expect(screen.getByText(t("errors.NETWORK_ERROR"))).toBeTruthy();
    expect(counter.calls()).toBe(2);
    expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
  });

  it("shows the start failure, with trace id and message, when the server is unavailable", async () => {
    const server = failingServer(
      serverError(ErrorCode.SERVICE_UNAVAILABLE, {}, TRACE_ID),
    );
    renderApp({ server });
    expect(await screen.findByText(t("startFailed.title"))).toBeTruthy();
    expect(screen.getByText(t("errors.SERVICE_UNAVAILABLE"))).toBeTruthy();
    expect(screen.getByText(TRACE_ID)).toBeTruthy();
    expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
    expect(getMeCalls(server)).toBe(1);
  });

  it("shows the start failure for a proxy's bare unavailable, with the id sent", async () => {
    const server = failingServer(
      new ConnectError("no server", Code.Unavailable),
    );
    renderApp({ server });
    expect(await screen.findByText(t("startFailed.title"))).toBeTruthy();
    expect(screen.getByText(t("errors.SERVICE_UNAVAILABLE"))).toBeTruthy();
    const sent = server.received[0]?.traceId;
    expect(sent).toBeTruthy();
    expect(screen.getByText(sent as string)).toBeTruthy();
    expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
  });

  it("shows the start failure for any other failure, never sign-in", async () => {
    renderApp({
      server: failingServer(serverError(ErrorCode.INTERNAL, {}, TRACE_ID)),
    });
    expect(await screen.findByText(t("startFailed.title"))).toBeTruthy();
    expect(screen.getByText(t("errors.INTERNAL"))).toBeTruthy();
    expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
  });

  it("shows the start failure, not sign-in, for a bare unauthenticated", async () => {
    renderApp({
      server: failingServer(new ConnectError("proxy", Code.Unauthenticated)),
    });
    expect(await screen.findByText(t("startFailed.title"))).toBeTruthy();
    expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
  });

  it("does not retry a failure that is not a network failure", async () => {
    const server = failingServer(serverError(ErrorCode.TIMEOUT));
    renderApp({ server });
    await screen.findByText(t("startFailed.title"));
    expect(getMeCalls(server)).toBe(1);
  });

  it("reads the user again when 'try again' is used", async () => {
    let failing = true;
    const server = createFakeServer({
      user: {
        getMe: () => {
          if (failing) {
            throw serverError(ErrorCode.SERVICE_UNAVAILABLE);
          }
          return { user: aUser({ displayName: "Grace" }) };
        },
      },
    });
    renderApp({ server });
    await screen.findByText(t("startFailed.title"));
    expect(getMeCalls(server)).toBe(1);

    failing = false;
    fireEvent.click(
      screen.getByRole("button", { name: t("startFailed.retry") }),
    );
    expect(
      await screen.findByText(t("home.welcome", { name: "Grace" })),
    ).toBeTruthy();
    expect(getMeCalls(server)).toBe(2);
  });

  it("shows the start failure again when 'try again' fails again", async () => {
    const server = failingServer(serverError(ErrorCode.INTERNAL));
    renderApp({ server });
    await screen.findByText(t("startFailed.title"));
    fireEvent.click(
      screen.getByRole("button", { name: t("startFailed.retry") }),
    );
    await waitFor(() => {
      expect(getMeCalls(server)).toBe(2);
    });
    expect(await screen.findByText(t("startFailed.title"))).toBeTruthy();
  });

  it.each([["1"], ["7"]])(
    "builds the RATE_LIMITED message with retry_after %s",
    async (seconds) => {
      renderApp({
        server: failingServer(
          serverError(ErrorCode.RATE_LIMITED, { retry_after: seconds }),
        ),
      });
      await screen.findByText(t("startFailed.title"));
      expect(
        screen.getByText(
          t("errors.RATE_LIMITED", { retry_after: Number(seconds) }),
        ),
      ).toBeTruthy();
    },
  );

  it.each([
    [
      "a known reason",
      { reason: "BID_REASON_OUT_OF_RANGE", min: "0", max: "5" },
      t("errors.BID_NOT_ALLOWED", {
        reason: "BID_REASON_OUT_OF_RANGE",
        min: "0",
        max: "5",
      }),
    ],
    [
      "another known reason",
      { reason: "BID_REASON_ZERO_LIMIT" },
      t("errors.BID_NOT_ALLOWED", { reason: "BID_REASON_ZERO_LIMIT" }),
    ],
    [
      "a reason the messages do not name",
      { reason: "BID_REASON_NEW", min: "0", max: "5" },
      t("errors.BID_NOT_ALLOWED", { reason: "BID_REASON_NEW" }),
    ],
  ])(
    "builds the BID_NOT_ALLOWED message with %s",
    async (_name, params, expected) => {
      renderApp({
        server: failingServer(serverError(ErrorCode.BID_NOT_ALLOWED, params)),
      });
      await screen.findByText(t("startFailed.title"));
      expect(screen.getByText(expected)).toBeTruthy();
    },
  );

  it("shows no toast for a failure to start", async () => {
    renderApp({ server: failingServer(serverError(ErrorCode.INTERNAL)) });
    await screen.findByText(t("startFailed.title"));
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("pages", () => {
  it("says so, with a link home, at an address no route has", async () => {
    renderApp({ server: signedInServer(), path: "/no/such/page" });
    expect(await screen.findByText(t("notFound.title"))).toBeTruthy();
    expect(screen.getByText(t("notFound.body"))).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: t("notFound.home") })
        .getAttribute("href"),
    ).toBe("/");
  });

  it("keeps the header at an unknown address", async () => {
    renderApp({ server: signedInServer(), path: "/no/such/page" });
    await screen.findByText(t("notFound.title"));
    expect(
      screen.getByRole("button", { name: t("header.signOut") }),
    ).toBeTruthy();
  });

  it("goes home by the link", async () => {
    const { history } = renderApp({
      server: signedInServer(),
      path: "/no/such/page",
    });
    fireEvent.click(
      await screen.findByRole("link", { name: t("notFound.home") }),
    );
    expect(
      await screen.findByText(t("home.welcome", { name: "Ada" })),
    ).toBeTruthy();
    expect(history.location.pathname).toBe("/");
    expect(screen.queryByText(t("notFound.title"))).toBeNull();
  });

  it("goes home by the header's name", async () => {
    const { history } = renderApp({
      server: signedInServer(),
      path: "/no/such/page",
    });
    await screen.findByText(t("notFound.title"));
    fireEvent.click(screen.getByRole("link", { name: t("app.name") }));
    expect(
      await screen.findByText(t("home.welcome", { name: "Ada" })),
    ).toBeTruthy();
    expect(history.location.pathname).toBe("/");
  });

  it("shows sign-in, not the not-found page, to someone signed out", async () => {
    renderApp({ server: signedOutServer(), path: "/no/such/page" });
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
    expect(screen.queryByText(t("notFound.title"))).toBeNull();
  });
});

describe("signing out", () => {
  async function signedInApp(options: Parameters<typeof renderApp>[0]) {
    const rendered = renderApp(options);
    await screen.findByText(t("home.welcome", { name: "Ada" }));
    return rendered;
  }
  const signOutButton = () =>
    screen.getByRole("button", { name: t("header.signOut") });

  it("shows sign-in at the same address once the session has ended", async () => {
    const { signOut, history } = await signedInApp({
      server: signedInServer(),
      path: "/",
    });
    fireEvent.click(signOutButton());
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
    expect(signOut).toHaveBeenCalledTimes(1);
    expect(history.location.pathname).toBe("/");
    expect(
      screen.queryByRole("button", { name: t("header.signOut") }),
    ).toBeNull();
  });

  it("returns to the address signed out from", async () => {
    await signedInApp({ server: signedInServer(), path: "/" });
    fireEvent.click(signOutButton());
    await screen.findByText(t("signIn.prompt"));
    expect(returnTo()).toBe("/");
  });

  it("disables the button while signing out", async () => {
    let finish: () => void = () => undefined;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    await signedInApp({ server: signedInServer(), signOut: () => pending });
    fireEvent.click(signOutButton());
    const button = await screen.findByRole("button", {
      name: t("header.signingOut"),
    });
    expect((button as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(button);

    await act(async () => {
      finish();
      await pending;
    });
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
  });

  it("calls signOut once even if the pending button is clicked again", async () => {
    const { signOut } = await signedInApp({
      server: signedInServer(),
      signOut: () => new Promise<void>(() => undefined),
    });
    fireEvent.click(signOutButton());
    const button = await screen.findByRole("button", {
      name: t("header.signingOut"),
    });
    fireEvent.click(button);
    expect(signOut).toHaveBeenCalledTimes(1);
  });

  describe("when it fails", () => {
    const failure = () => new ApiError("SERVICE_UNAVAILABLE", {}, TRACE_ID);

    it("shows an error toast with the message and trace id", async () => {
      await signedInApp({
        server: signedInServer(),
        signOut: () => Promise.reject(failure()),
      });
      fireEvent.click(signOutButton());
      const alert = await screen.findByRole("alert");
      expect(alert.textContent).toContain(t("errors.SERVICE_UNAVAILABLE"));
      expect(alert.textContent).toContain(TRACE_ID);
    });

    it("stays signed in and enables the button again", async () => {
      await signedInApp({
        server: signedInServer(),
        signOut: () => Promise.reject(failure()),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      const button = screen.getByRole("button", { name: t("header.signOut") });
      expect((button as HTMLButtonElement).disabled).toBe(false);
      expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
    });

    it("can be tried again", async () => {
      let fail = true;
      const { signOut } = await signedInApp({
        server: signedInServer(),
        signOut: () => (fail ? Promise.reject(failure()) : Promise.resolve()),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      fail = false;
      fireEvent.click(signOutButton());
      expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
      expect(signOut).toHaveBeenCalledTimes(2);
    });

    it("keeps the toast until it is dismissed", async () => {
      await signedInApp({
        server: signedInServer(),
        signOut: () => Promise.reject(failure()),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      await act(async () => {
        await Promise.resolve();
      });
      expect(screen.getByRole("alert")).toBeTruthy();
    });

    it("removes the toast when it is dismissed", async () => {
      await signedInApp({
        server: signedInServer(),
        signOut: () => Promise.reject(failure()),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      fireEvent.click(screen.getByRole("button", { name: t("toast.dismiss") }));
      expect(screen.queryByRole("alert")).toBeNull();
    });

    it("copies the trace id with the copy button", async () => {
      const writeText = vi.fn(() => Promise.resolve());
      Object.defineProperty(navigator, "clipboard", {
        value: { writeText },
        configurable: true,
      });
      await signedInApp({
        server: signedInServer(),
        signOut: () => Promise.reject(failure()),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      fireEvent.click(screen.getByRole("button", { name: t("traceId.copy") }));
      expect(writeText).toHaveBeenCalledTimes(1);
      expect(writeText).toHaveBeenCalledWith(TRACE_ID);
      expect(
        await screen.findByRole("button", { name: t("traceId.copied") }),
      ).toBeTruthy();
    });

    it("keeps the trace id on screen when copying fails", async () => {
      const writeText = vi.fn(() => Promise.reject(new Error("denied")));
      Object.defineProperty(navigator, "clipboard", {
        value: { writeText },
        configurable: true,
      });
      await signedInApp({
        server: signedInServer(),
        signOut: () => Promise.reject(failure()),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      fireEvent.click(screen.getByRole("button", { name: t("traceId.copy") }));
      await waitFor(() => {
        expect(writeText).toHaveBeenCalled();
      });
      expect(screen.getByText(TRACE_ID)).toBeTruthy();
    });
  });
});

describe("language", () => {
  it.each(LOCALES)("shows the page in %s and sets lang", async (locale) => {
    const translate = createTranslator({
      locale,
      messages: MESSAGES[locale],
    });
    renderApp({ server: signedInServer("Grace"), languages: [locale] });
    expect(
      await screen.findByText(translate("home.welcome", { name: "Grace" })),
    ).toBeTruthy();
    expect(document.documentElement.lang).toBe(locale);
  });

  it("picks the locale sharing the language of the browser's", async () => {
    renderApp({ server: signedInServer(), languages: ["fr-CA"] });
    await screen.findByRole("button", {
      name: createTranslator({
        locale: "fr-FR",
        messages: MESSAGES["fr-FR"],
      })("header.signOut"),
    });
    expect(document.documentElement.lang).toBe("fr-FR");
  });

  it("follows the browser's order of preference", async () => {
    renderApp({
      server: signedInServer(),
      languages: ["ja", "de-AT", "fr-FR"],
    });
    await screen.findByRole("button", {
      name: createTranslator({
        locale: "de-DE",
        messages: MESSAGES["de-DE"],
      })("header.signOut"),
    });
    expect(document.documentElement.lang).toBe("de-DE");
  });

  it("falls back to en-GB with no match", async () => {
    renderApp({ server: signedInServer(), languages: ["ja", "zh-CN"] });
    await screen.findByText(t("home.welcome", { name: "Ada" }));
    expect(document.documentElement.lang).toBe("en-GB");
  });

  it("shows sign-in in the chosen language too", async () => {
    renderApp({ server: signedOutServer(), languages: ["it"] });
    const italian = createTranslator({
      locale: "it-IT",
      messages: MESSAGES["it-IT"],
    });
    expect(await screen.findByText(italian("signIn.prompt"))).toBeTruthy();
    expect(document.documentElement.lang).toBe("it-IT");
  });
});
