import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "./apiError";
import { signOut } from "./auth";

afterEach(() => {
  vi.unstubAllGlobals();
});

function answerWith(response: Response | Error) {
  const fetchMock = vi.fn(() =>
    response instanceof Error
      ? Promise.reject(response)
      : Promise.resolve(response),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

async function failureOf(): Promise<ApiError> {
  try {
    await signOut();
  } catch (reason) {
    expect(reason).toBeInstanceOf(ApiError);
    return reason as ApiError;
  }
  throw new Error("signOut did not fail");
}

describe("signOut", () => {
  it("posts to the sign-out endpoint with a trace id", async () => {
    const fetchMock = answerWith(new Response(null, { status: 204 }));
    await signOut();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ];
    expect(url).toBe("/api/auth/sign-out");
    expect(init.method).toBe("POST");
    const id = new Headers(init.headers).get("X-Trace-Id");
    expect(id).toMatch(/^[0-9a-f]{32}$/);
  });

  it("uses a new trace id for each call", async () => {
    const fetchMock = answerWith(new Response(null, { status: 204 }));
    await signOut();
    await signOut();
    const ids = fetchMock.mock.calls.map((call) =>
      new Headers((call as unknown as [string, RequestInit])[1].headers).get(
        "X-Trace-Id",
      ),
    );
    expect(ids[0]).not.toBe(ids[1]);
  });

  it("succeeds on a successful answer", async () => {
    answerWith(new Response(null, { status: 200 }));
    await expect(signOut()).resolves.toBeUndefined();
  });

  it("fails with NETWORK_ERROR when no answer arrives", async () => {
    const fetchMock = answerWith(new TypeError("Failed to fetch"));
    const error = await failureOf();
    expect(error.code).toBe("NETWORK_ERROR");
    const init = (
      fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    )[1];
    expect(error.traceId).toBe(new Headers(init.headers).get("X-Trace-Id"));
  });

  it("fails with RATE_LIMITED and retry_after for 429 with Retry-After", async () => {
    answerWith(
      new Response(null, { status: 429, headers: { "Retry-After": "30" } }),
    );
    const error = await failureOf();
    expect(error.code).toBe("RATE_LIMITED");
    expect(error.params).toEqual({ retry_after: "30" });
  });

  it("fails with UNKNOWN for 429 without Retry-After", async () => {
    answerWith(new Response(null, { status: 429 }));
    const error = await failureOf();
    expect(error.code).toBe("UNKNOWN");
  });

  it.each([502, 503, 504])(
    "fails with SERVICE_UNAVAILABLE for %i",
    async (status) => {
      const fetchMock = answerWith(new Response(null, { status }));
      const error = await failureOf();
      expect(error.code).toBe("SERVICE_UNAVAILABLE");
      const init = (
        fetchMock.mock.calls[0] as unknown as [string, RequestInit]
      )[1];
      expect(error.traceId).toBe(new Headers(init.headers).get("X-Trace-Id"));
    },
  );

  it.each([400, 401, 403, 404, 500, 501])(
    "fails with UNKNOWN for %i",
    async (status) => {
      answerWith(new Response(null, { status }));
      const error = await failureOf();
      expect(error.code).toBe("UNKNOWN");
    },
  );

  it("does not give a Retry-After on another status a RATE_LIMITED code", async () => {
    answerWith(
      new Response(null, { status: 500, headers: { "Retry-After": "30" } }),
    );
    const error = await failureOf();
    expect(error.code).toBe("UNKNOWN");
  });
});
