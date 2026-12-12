// @vitest-environment jsdom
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
import { driveStreams, type UserStreams } from "../test/drivenStreams";
import { renderApp, t } from "../test/renderApp";
import { INDICATOR_DELAY_MS } from "../live/timings";

const TRACE_ID = "fedcba9876543210fedcba9876543210";

afterEach(() => {
  Reflect.deleteProperty(navigator, "clipboard");
});

function signedInServer(displayName = "Ada", streams?: UserStreams) {
  return createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ displayName }) }),
      ...(streams && { watchUser: streams.handler }),
    },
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

  it("retries a network failure after the back-off and shows the page when it works", async () => {
    const server = signedInServer();
    const counter = offlineFor(server, 1);
    const { clock } = renderApp({ server });
    await act(() => clock.advance(0));
    await act(() => clock.advance(499));
    expect(counter.calls()).toBe(1);
    expect(screen.getByText(t("loading"))).toBeTruthy();

    await act(() => clock.advance(1));
    expect(
      await screen.findByText(t("home.welcome", { name: "Ada" })),
    ).toBeTruthy();
    expect(getMeCalls(server)).toBe(1);
  });

  it.each([
    ["the network fails", null, "NETWORK_ERROR"],
    [
      "the server is unavailable",
      serverError(ErrorCode.SERVICE_UNAVAILABLE),
      "SERVICE_UNAVAILABLE",
    ],
    [
      "a proxy answers unavailable",
      new ConnectError("no server", Code.Unavailable),
      "SERVICE_UNAVAILABLE",
    ],
    ["the server times out", serverError(ErrorCode.TIMEOUT), "TIMEOUT"],
  ] as const)(
    "keeps retrying while %s, with the indicator, never the start failure",
    async (_name, error, code) => {
      const server = error ? failingServer(error) : signedInServer();
      if (!error) {
        offlineFor(server, Infinity);
      }
      const { clock } = renderApp({ server });
      await act(() => clock.advance(INDICATOR_DELAY_MS - 1));
      expect(screen.queryByRole("status")).toBeNull();

      await act(() => clock.advance(60_000));
      expect(screen.getByText(t("loading"))).toBeTruthy();
      expect(screen.getByRole("status").textContent).toContain(
        t("connection.reconnecting"),
      );
      expect(screen.queryByText(t("startFailed.title"))).toBeNull();
      expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
      expect(screen.queryByRole("alert")).toBeNull();

      fireEvent.click(
        screen.getByRole("button", { name: t("connection.details") }),
      );
      expect(screen.getByText(t(`errors.${code}`))).toBeTruthy();
    },
  );

  it("shows the page and clears the indicator once the server answers", async () => {
    let failing = true;
    const streams: UserStreams = driveStreams();
    const server = createFakeServer({
      user: {
        getMe: () => {
          if (failing) {
            throw serverError(ErrorCode.SERVICE_UNAVAILABLE);
          }
          return { user: aUser({ displayName: "Grace" }) };
        },
        watchUser: streams.handler,
      },
    });
    const { clock } = renderApp({ server });
    await act(() => clock.advance(10_000));
    expect(screen.getByRole("status")).toBeTruthy();

    failing = false;
    await act(() => clock.advance(10_000));
    expect(
      await screen.findByText(t("home.welcome", { name: "Grace" })),
    ).toBeTruthy();
    streams.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "a" } },
    });
    await act(() => clock.advance(0));
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("retries at once when the page wakes", async () => {
    const server = failingServer(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    const { clock, wake } = renderApp({ server });
    await act(() => clock.advance(5_000));
    const calls = getMeCalls(server);
    wake.fire();
    await act(() => clock.advance(0));
    expect(getMeCalls(server)).toBe(calls + 1);
  });

  it("waits as long as a rate limit says before reading again, wake-ups or not", async () => {
    const server = failingServer(
      serverError(ErrorCode.RATE_LIMITED, { retry_after: "7" }),
    );
    const { clock, wake } = renderApp({ server });
    await act(() => clock.advance(1_000));
    wake.fire();
    await act(() => clock.advance(5_999));
    expect(getMeCalls(server)).toBe(1);
    await act(() => clock.advance(1));
    expect(getMeCalls(server)).toBe(2);
  });

  it("shows the start failure, with trace id and message, for a failure waiting cannot cure", async () => {
    const server = failingServer(serverError(ErrorCode.INTERNAL, {}, TRACE_ID));
    renderApp({ server });
    expect(await screen.findByText(t("startFailed.title"))).toBeTruthy();
    expect(screen.getByText(t("errors.INTERNAL"))).toBeTruthy();
    expect(screen.getByText(TRACE_ID)).toBeTruthy();
    expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
    expect(getMeCalls(server)).toBe(1);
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

  it("does not retry a failure that waiting cannot cure", async () => {
    const server = failingServer(serverError(ErrorCode.INTERNAL));
    const { clock } = renderApp({ server });
    await screen.findByText(t("startFailed.title"));
    await act(() => clock.advance(60_000));
    expect(getMeCalls(server)).toBe(1);
  });

  it("reads the user again when 'try again' is used", async () => {
    let failing = true;
    const server = createFakeServer({
      user: {
        getMe: () => {
          if (failing) {
            throw serverError(ErrorCode.INTERNAL);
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
      const { clock } = renderApp({
        server: failingServer(
          serverError(ErrorCode.RATE_LIMITED, { retry_after: seconds }),
        ),
      });
      await act(() => clock.advance(INDICATOR_DELAY_MS));
      fireEvent.click(
        screen.getByRole("button", { name: t("connection.details") }),
      );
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

describe("the user stream", () => {
  async function signedIn(streams: UserStreams) {
    const rendered = renderApp({ server: signedInServer("Ada", streams) });
    await screen.findByText(t("home.welcome", { name: "Ada" }));
    await act(() => rendered.clock.advance(0));
    return rendered;
  }

  it("is opened once someone is signed in, holding no list", async () => {
    const streams: UserStreams = driveStreams();
    await signedIn(streams);
    expect(streams.open()).toBe(1);
    expect(streams.requests.map((r) => r.lastToken)).toEqual([""]);
  });

  it("is not opened for someone signed out", async () => {
    const streams: UserStreams = driveStreams();
    const server = createFakeServer({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
        watchUser: streams.handler,
      },
    });
    const { clock } = renderApp({ server });
    await screen.findByText(t("signIn.prompt"));
    await act(() => clock.advance(60_000));
    expect(streams.requests).toHaveLength(0);
  });

  it("is closed on signing out", async () => {
    const streams: UserStreams = driveStreams();
    const { clock } = await signedIn(streams);
    fireEvent.click(screen.getByRole("button", { name: t("header.signOut") }));
    await screen.findByText(t("signIn.prompt"));
    await act(() => clock.advance(60_000));
    expect(streams.open()).toBe(0);
    expect(streams.requests).toHaveLength(1);
  });

  it("is reopened with the token of the list it holds", async () => {
    const streams: UserStreams = driveStreams();
    const { clock } = await signedIn(streams);
    streams.send({
      message: {
        case: "waitingGames",
        value: { gameIds: [4n, 2n], token: "list-1" },
      },
    });
    await act(() => clock.advance(0));
    streams.end();
    await act(() => clock.advance(0));
    expect(streams.requests.map((r) => r.lastToken)).toEqual(["", "list-1"]);
  });

  it("is reopened when a heartbeat names another list", async () => {
    const streams: UserStreams = driveStreams();
    const { clock } = await signedIn(streams);
    streams.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "a" } },
    });
    streams.send({ message: { case: "heartbeat", value: { token: "b" } } });
    await act(() => clock.advance(0));
    expect(streams.requests.map((r) => r.lastToken)).toEqual(["", "a"]);
  });
});

describe("the reconnecting indicator", () => {
  async function cutOff() {
    const streams: UserStreams = driveStreams();
    const server = signedInServer("Ada", streams);
    const rendered = renderApp({ server });
    await screen.findByText(t("home.welcome", { name: "Ada" }));
    await act(() => rendered.clock.advance(0));
    streams.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "a" } },
    });
    await act(() => rendered.clock.advance(0));
    server.offline = true;
    server.dropStreams();
    return { ...rendered, server, streams };
  }

  it("shows once a stream has been down for the delay, not before", async () => {
    const { clock } = await cutOff();
    await act(() => clock.advance(INDICATOR_DELAY_MS - 1));
    expect(screen.queryByRole("status")).toBeNull();
    await act(() => clock.advance(1));
    expect(screen.getByRole("status").textContent).toContain(
      t("connection.reconnecting"),
    );
  });

  it("raises no toast for a stream's failure", async () => {
    const { clock } = await cutOff();
    await act(() => clock.advance(60_000));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("keeps its details folded until asked", async () => {
    const { clock } = await cutOff();
    await act(() => clock.advance(INDICATOR_DELAY_MS));
    const details = screen.getByRole("button", {
      name: t("connection.details"),
    });
    expect(details.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText(t("errors.NETWORK_ERROR"))).toBeNull();

    fireEvent.click(details);
    expect(details.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText(t("errors.NETWORK_ERROR"))).toBeTruthy();
    expect(screen.getByText(t("traceId.label"))).toBeTruthy();

    fireEvent.click(details);
    expect(screen.queryByText(t("errors.NETWORK_ERROR"))).toBeNull();
  });

  it("shows the trace id of the latest failure", async () => {
    const streams: UserStreams = driveStreams();
    const { clock } = renderApp({ server: signedInServer("Ada", streams) });
    await screen.findByText(t("home.welcome", { name: "Ada" }));
    await act(() => clock.advance(0));
    streams.fail(serverError(ErrorCode.INTERNAL, {}, TRACE_ID));
    await act(() => clock.advance(INDICATOR_DELAY_MS));
    fireEvent.click(
      screen.getByRole("button", { name: t("connection.details") }),
    );
    expect(screen.getByText(t("errors.INTERNAL"))).toBeTruthy();
    expect(screen.getByText(TRACE_ID)).toBeTruthy();
  });

  it("clears by itself when the stream is back", async () => {
    const { clock, server, streams, wake } = await cutOff();
    await act(() => clock.advance(30_000));
    expect(screen.getByRole("status")).toBeTruthy();

    server.offline = false;
    wake.fire();
    await act(() => clock.advance(0));
    streams.send({ message: { case: "heartbeat", value: { token: "a" } } });
    await act(() => clock.advance(0));
    expect(screen.queryByRole("status")).toBeNull();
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
