import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode, ErrorDetailSchema } from "../gen/nommie/v1/error_pb";
import {
  createFakeServer,
  aUser,
  serverError,
  type FakeHandlers,
  type FakeServer,
} from "../test/fakeServer";
import { ApiError } from "./apiError";
import { createApi } from "./client";

const TRACE_ID = /^[0-9a-f]{32}$/;
const SERVER_TRACE_ID = "0123456789abcdef0123456789abcdef";

function setup(handlers: FakeHandlers = {}) {
  const server = createFakeServer(handlers);
  const onSignedOut = vi.fn();
  const api = createApi({
    transport: server.transport,
    build: "",
    onSignedOut,
    onTooOld: vi.fn(),
  });
  return { server, api, onSignedOut };
}

async function failureOf(call: () => Promise<unknown>): Promise<ApiError> {
  try {
    await call();
  } catch (reason) {
    expect(reason).toBeInstanceOf(ApiError);
    return reason as ApiError;
  }
  throw new Error("the call did not fail");
}

function sentTraceId(server: FakeServer, index = 0): string {
  const id = server.received[index]?.traceId;
  if (id === null || id === undefined) {
    throw new Error("the server received no trace id");
  }
  return id;
}

const watch = (api: ReturnType<typeof setup>["api"]) =>
  api.game.watchGame({ gameId: 1n, lastVersion: 0n });

async function drain(stream: AsyncIterable<unknown>): Promise<void> {
  const messages: unknown[] = [];
  for await (const message of stream) {
    messages.push(message);
  }
}

describe("trace ids", () => {
  it("sends a different trace id with each stream and call", async () => {
    const { server, api } = setup({
      user: { getMe: () => ({ user: aUser() }) },
      game: {
        // eslint-disable-next-line @typescript-eslint/require-await
        async *watchGame() {
          yield { message: { case: "heartbeat", value: { version: 1n } } };
        },
      },
    });
    await drain(watch(api));
    await drain(watch(api));
    await api.user.getMe({});
    const ids = server.received.map((call) => call.traceId);
    expect(new Set(ids).size).toBe(3);
  });
});

describe("failures with the server's ErrorDetail", () => {
  it("takes the code, parameters and trace id from the detail", async () => {
    const { api } = setup({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.RATE_LIMITED, { retry_after: "7" });
        },
      },
    });
    const error = await failureOf(() => api.user.getMe({}));
    expect(error.code).toBe("RATE_LIMITED");
    expect(error.params).toEqual({ retry_after: "7" });
    expect(error.traceId).toBe(SERVER_TRACE_ID);
  });

  it("uses the trace id sent when the detail has none", async () => {
    const { server, api } = setup({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.INTERNAL, {}, "");
        },
      },
    });
    const error = await failureOf(() => api.user.getMe({}));
    expect(error.code).toBe("INTERNAL");
    expect(error.traceId).toBe(sentTraceId(server));
  });

  it("gives a code this page does not know the code UNKNOWN", async () => {
    const { api } = setup({
      user: {
        getMe: () => {
          throw serverError(9999 as unknown as ErrorCode, { a: "b" });
        },
      },
    });
    const error = await failureOf(() => api.user.getMe({}));
    expect(error.code).toBe("UNKNOWN");
    expect(error.traceId).toBe(SERVER_TRACE_ID);
  });
});

describe("failures without an ErrorDetail", () => {
  const cases: [string, Code, string][] = [
    ["unavailable", Code.Unavailable, "SERVICE_UNAVAILABLE"],
    ["deadline_exceeded", Code.DeadlineExceeded, "TIMEOUT"],
    ["unauthenticated", Code.Unauthenticated, "UNKNOWN"],
    ["internal", Code.Internal, "UNKNOWN"],
  ];

  it.each(cases)(
    "reads Connect code %s as %s-coded failure",
    async (_name, connectCode, expected) => {
      const { server, api } = setup({
        user: {
          getMe: () => {
            throw new ConnectError("from a proxy", connectCode);
          },
        },
      });
      const error = await failureOf(() => api.user.getMe({}));
      expect(error.code).toBe(expected);
      expect(error.traceId).toBe(sentTraceId(server));
    },
  );

  it("reports NETWORK_ERROR when no answer arrives", async () => {
    const { server, api } = setup();
    server.offline = true;
    const error = await failureOf(() => api.user.getMe({}));
    expect(error.code).toBe("NETWORK_ERROR");
    expect(error.traceId).toMatch(TRACE_ID);
  });

  it("reports NETWORK_ERROR when no answer arrives for a stream", async () => {
    const { server, api } = setup();
    server.offline = true;
    const error = await failureOf(() => drain(watch(api)));
    expect(error.code).toBe("NETWORK_ERROR");
  });
});

describe("the signed-out reaction", () => {
  it("fires for the server's UNAUTHENTICATED", async () => {
    const { api, onSignedOut } = setup({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      },
    });
    const error = await failureOf(() => api.user.getMe({}));
    expect(error.code).toBe("UNAUTHENTICATED");
    expect(onSignedOut).toHaveBeenCalledTimes(1);
  });

  it("fires for UNAUTHENTICATED on a stream that fails at once", async () => {
    const { api, onSignedOut } = setup({
      game: {
        // eslint-disable-next-line @typescript-eslint/require-await, require-yield
        async *watchGame() {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      },
    });
    const error = await failureOf(() => drain(watch(api)));
    expect(error.code).toBe("UNAUTHENTICATED");
    expect(onSignedOut).toHaveBeenCalledTimes(1);
  });

  it("does not fire for a bare Connect unauthenticated", async () => {
    const { api, onSignedOut } = setup({
      user: {
        getMe: () => {
          throw new ConnectError("proxy", Code.Unauthenticated);
        },
      },
    });
    const error = await failureOf(() => api.user.getMe({}));
    expect(error.code).toBe("UNKNOWN");
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it("does not fire for a detail whose Connect code is unauthenticated but whose code is another", async () => {
    const { api, onSignedOut } = setup({
      user: {
        getMe: () => {
          throw new ConnectError("mixed", Code.Unauthenticated, undefined, [
            {
              desc: ErrorDetailSchema,
              value: {
                code: ErrorCode.INTERNAL,
                params: {},
                traceId: SERVER_TRACE_ID,
              },
            },
          ]);
        },
      },
    });
    const error = await failureOf(() => api.user.getMe({}));
    expect(error.code).toBe("INTERNAL");
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it.each([
    ErrorCode.SERVICE_UNAVAILABLE,
    ErrorCode.TIMEOUT,
    ErrorCode.INTERNAL,
    ErrorCode.RATE_LIMITED,
  ])("does not fire for server code %s", async (code) => {
    const { api, onSignedOut } = setup({
      user: {
        getMe: () => {
          throw serverError(code);
        },
      },
    });
    await failureOf(() => api.user.getMe({}));
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it("does not fire when no answer arrives", async () => {
    const { server, api, onSignedOut } = setup();
    server.offline = true;
    await failureOf(() => api.user.getMe({}));
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it.each([Code.Unavailable, Code.DeadlineExceeded])(
    "does not fire for a bare Connect code %s",
    async (connectCode) => {
      const { api, onSignedOut } = setup({
        user: {
          getMe: () => {
            throw new ConnectError("proxy", connectCode);
          },
        },
      });
      await failureOf(() => api.user.getMe({}));
      expect(onSignedOut).not.toHaveBeenCalled();
    },
  );

  it("does not fire for a successful call", async () => {
    const { api, onSignedOut } = setup({
      user: { getMe: () => ({ user: aUser() }) },
    });
    await api.user.getMe({});
    expect(onSignedOut).not.toHaveBeenCalled();
  });
});

describe("a stream that fails part-way", () => {
  it("delivers the earlier messages, then fails with an ApiError", async () => {
    const { server, api } = setup({
      game: {
        // eslint-disable-next-line @typescript-eslint/require-await
        async *watchGame() {
          yield { message: { case: "heartbeat", value: { version: 1n } } };
          yield { message: { case: "heartbeat", value: { version: 2n } } };
          throw serverError(ErrorCode.VERSION_CONFLICT, { x: "y" });
        },
      },
    });
    const versions: bigint[] = [];
    const error = await failureOf(async () => {
      for await (const message of watch(api)) {
        if (message.message.case === "heartbeat") {
          versions.push(message.message.value.version);
        }
      }
    });
    expect(versions).toEqual([1n, 2n]);
    expect(error.code).toBe("VERSION_CONFLICT");
    expect(error.params).toEqual({ x: "y" });
    expect(error.traceId).toBe(SERVER_TRACE_ID);
    expect(server.received).toHaveLength(1);
  });

  it("fires the signed-out reaction when the stream fails with UNAUTHENTICATED", async () => {
    const { api, onSignedOut } = setup({
      game: {
        // eslint-disable-next-line @typescript-eslint/require-await
        async *watchGame() {
          yield { message: { case: "heartbeat", value: { version: 1n } } };
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      },
    });
    await failureOf(() => drain(watch(api)));
    expect(onSignedOut).toHaveBeenCalledTimes(1);
  });
});
