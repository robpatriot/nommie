import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "./apiError";
import { signOutElsewhere } from "./auth";

const RENEW = "/api/auth/renew-session";
const ELSEWHERE = "/api/auth/sign-out-elsewhere";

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
    await signOutElsewhere();
  } catch (reason) {
    expect(reason).toBeInstanceOf(ApiError);
    return reason as ApiError;
  }
  throw new Error("signOutElsewhere did not fail");
}

/** Every way either call can fail, and the code it is given. */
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

describe("signOutElsewhere", () => {
  it("posts to renew-session, then to sign-out-elsewhere, each once", async () => {
    const fetchMock = answerWith(ok(), ok());
    await expect(signOutElsewhere()).resolves.toBeUndefined();
    expect(urls(fetchMock)).toEqual([RENEW, ELSEWHERE]);
    expect(fetchMock.mock.calls.map((call) => call[1].method)).toEqual([
      "POST",
      "POST",
    ]);
    expect(fetchMock.mock.calls.map((call) => call[1].credentials)).toEqual([
      "same-origin",
      "same-origin",
    ]);
  });

  it("gives each request a trace id of its own", async () => {
    const fetchMock = answerWith(ok(), ok());
    await signOutElsewhere();
    const first = traceIdOf(fetchMock, 0);
    const second = traceIdOf(fetchMock, 1);
    expect(first).toMatch(/^[0-9a-f]{32}$/);
    expect(second).toMatch(/^[0-9a-f]{32}$/);
    expect(first).not.toBe(second);
  });

  it("does not make the second call before the first has succeeded", async () => {
    let answer: (response: Response) => void = () => undefined;
    const fetchMock = vi.fn((url: string) =>
      url === RENEW
        ? new Promise<Response>((resolve) => {
            answer = resolve;
          })
        : Promise.resolve(ok()),
    );
    vi.stubGlobal("fetch", fetchMock);

    const done = signOutElsewhere();
    for (let i = 0; i < 20; i++) await Promise.resolve();
    expect(fetchMock.mock.calls.map((call) => call[0])).toEqual([RENEW]);

    answer(ok());
    await done;
    expect(fetchMock.mock.calls.map((call) => call[0])).toEqual([
      RENEW,
      ELSEWHERE,
    ]);
  });

  it("does not succeed before the second call has been answered", async () => {
    let answer: (response: Response) => void = () => undefined;
    const fetchMock = vi.fn((url: string) =>
      url === RENEW
        ? Promise.resolve(ok())
        : new Promise<Response>((resolve) => {
            answer = resolve;
          }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const succeeded = vi.fn();
    const done = signOutElsewhere().then(succeeded);
    for (let i = 0; i < 20; i++) await Promise.resolve();
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(succeeded).not.toHaveBeenCalled();

    answer(ok());
    await done;
    expect(succeeded).toHaveBeenCalledTimes(1);
  });

  describe.each(FAILURES)("when a call gets %s", (_what, answer, code) => {
    it(`fails with ${code} from renew-session, and ends no other session`, async () => {
      const fetchMock = answerWith(answer(), ok());
      const error = await failureOf();
      expect(error.code).toBe(code);
      expect(error.traceId).toBe(traceIdOf(fetchMock, 0));
      expect(urls(fetchMock)).toEqual([RENEW]);
    });

    it(`fails with ${code} from sign-out-elsewhere`, async () => {
      const fetchMock = answerWith(ok(), answer());
      const error = await failureOf();
      expect(error.code).toBe(code);
      expect(error.traceId).toBe(traceIdOf(fetchMock, 1));
      expect(urls(fetchMock)).toEqual([RENEW, ELSEWHERE]);
    });
  });

  it.each([
    ["renew-session", 0],
    ["sign-out-elsewhere", 1],
  ])(
    "fails with RATE_LIMITED and retry_after when %s answers 429 with Retry-After",
    async (_which, at) => {
      const limited = status(429, { "Retry-After": "30" });
      const fetchMock = answerWith(...(at === 0 ? [limited] : [ok(), limited]));
      const error = await failureOf();
      expect(error.code).toBe("RATE_LIMITED");
      expect(error.params).toEqual({ retry_after: "30" });
      expect(error.traceId).toBe(traceIdOf(fetchMock, at));
      expect(fetchMock).toHaveBeenCalledTimes(at + 1);
    },
  );

  it("begins with renew-session again after a failed second call", async () => {
    const fetchMock = answerWith(ok(), status(503), ok(), ok());
    await failureOf();
    await signOutElsewhere();
    expect(urls(fetchMock)).toEqual([RENEW, ELSEWHERE, RENEW, ELSEWHERE]);
  });
});
