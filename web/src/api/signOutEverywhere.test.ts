import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "./apiError";
import { signOutEverywhere } from "./auth";

const PATH = "/api/auth/sign-out-everywhere";

afterEach(() => {
  vi.unstubAllGlobals();
});

type Answer = Response | Error;

/** A fetch that gives each request in turn the next of the answers. */
function answerWith(...answers: Answer[]) {
  // The second parameter is declared so that the mock's calls keep it.
  const fetchMock = vi.fn((url: string, init: RequestInit) => {
    const answer = answers.shift();
    if (answer === undefined) {
      const method = init.method ?? "GET";
      return Promise.reject(new Error(`no answer for ${method} ${url}`));
    }
    return answer instanceof Error
      ? Promise.reject(answer)
      : Promise.resolve(answer);
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

type Fetch = ReturnType<typeof answerWith>;

const ok = () => new Response(null, { status: 204 });
const status = (code: number, headers?: Record<string, string>) =>
  new Response(null, { status: code, headers });

const urls = (fetchMock: Fetch) => fetchMock.mock.calls.map((call) => call[0]);
const traceIdOf = (fetchMock: Fetch, index: number) =>
  new Headers(fetchMock.mock.calls[index]?.[1].headers).get("X-Trace-Id");

async function failureOf(): Promise<ApiError> {
  try {
    await signOutEverywhere();
  } catch (reason) {
    expect(reason).toBeInstanceOf(ApiError);
    return reason as ApiError;
  }
  throw new Error("signOutEverywhere did not fail");
}

/** Every way the call can fail, and the code it is given. */
const FAILURES: [string, () => Answer, string][] = [
  ["no answer", () => new TypeError("Failed to fetch"), "NETWORK_ERROR"],
  ["401", () => status(401), "UNAUTHENTICATED"],
  ["403", () => status(403), "UNKNOWN"],
  ["400", () => status(400), "UNKNOWN"],
  ["500", () => status(500), "UNKNOWN"],
  ["429 without Retry-After", () => status(429), "UNKNOWN"],
  ["502", () => status(502), "SERVICE_UNAVAILABLE"],
  ["503", () => status(503), "SERVICE_UNAVAILABLE"],
  ["504", () => status(504), "SERVICE_UNAVAILABLE"],
];

describe("signOutEverywhere", () => {
  it("posts once, with same-origin credentials", async () => {
    const fetchMock = answerWith(ok());
    await expect(signOutEverywhere()).resolves.toBeUndefined();
    expect(urls(fetchMock)).toEqual([PATH]);
    expect(fetchMock.mock.calls[0]?.[1].method).toBe("POST");
    expect(fetchMock.mock.calls[0]?.[1].credentials).toBe("same-origin");
  });

  it("gives each request a trace id of its own", async () => {
    const fetchMock = answerWith(ok(), ok());
    await signOutEverywhere();
    await signOutEverywhere();
    const first = traceIdOf(fetchMock, 0);
    const second = traceIdOf(fetchMock, 1);
    expect(first).toMatch(/^[0-9a-f]{32}$/);
    expect(second).toMatch(/^[0-9a-f]{32}$/);
    expect(first).not.toBe(second);
  });

  it("does not succeed before the request has been answered", async () => {
    let answer: (response: Response) => void = () => undefined;
    const fetchMock = vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const succeeded = vi.fn();
    const done = signOutEverywhere().then(succeeded);
    for (let i = 0; i < 20; i++) await Promise.resolve();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(succeeded).not.toHaveBeenCalled();

    answer(ok());
    await done;
    expect(succeeded).toHaveBeenCalledTimes(1);
  });

  it.each(FAILURES)("fails on %s", async (_what, answer, code) => {
    const fetchMock = answerWith(answer());
    const error = await failureOf();
    expect(error.code).toBe(code);
    expect(error.traceId).toBe(traceIdOf(fetchMock, 0));
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("fails with RATE_LIMITED and retry_after on 429 with Retry-After", async () => {
    const fetchMock = answerWith(status(429, { "Retry-After": "30" }));
    const error = await failureOf();
    expect(error.code).toBe("RATE_LIMITED");
    expect(error.params).toEqual({ retry_after: "30" });
    expect(error.traceId).toBe(traceIdOf(fetchMock, 0));
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
