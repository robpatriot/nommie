import { Code, ConnectError } from "@connectrpc/connect";
import { browserClock, type Clock } from "../live/clock";
import { ApiError, type ApiErrorCode } from "./apiError";
import { limited } from "./limited";
import { newTraceId, TRACE_ID_HEADER } from "./traceId";

/** Where the browser goes to sign in; `docs/sign-in.md` describes the flow. */
export const SIGN_IN_PATH = "/api/auth/sign-in";
const SIGN_OUT_PATH = "/api/auth/sign-out";
const SIGN_OUT_EVERYWHERE_PATH = "/api/auth/sign-out-everywhere";

/** Ends the session on the server. */
export async function signOut(clock: Clock = browserClock): Promise<void> {
  await post(clock, SIGN_OUT_PATH, codeOfStatus);
}

/** Ends every session of the person, this browser's included. */
export async function signOutEverywhere(
  clock: Clock = browserClock,
): Promise<void> {
  // Unlike sign-out, it says 401 when the session has ended.
  await post(clock, SIGN_OUT_EVERYWHERE_PATH, (status) =>
    status === 401 ? "UNAUTHENTICATED" : codeOfStatus(status),
  );
}

/**
 * Posts to a sign-in endpoint. They are plain HTTP, not calls of the API,
 * so their failures carry no ErrorDetail; they are given the same shape as a
 * call's from their HTTP status, by `codeOf`.
 */
async function post(
  clock: Clock,
  path: string,
  codeOf: (status: number) => ApiErrorCode,
): Promise<void> {
  const traceId = newTraceId();
  let response: Response;
  try {
    response = await limited(clock, (signal) =>
      fetch(path, {
        method: "POST",
        credentials: "same-origin",
        headers: { [TRACE_ID_HEADER]: traceId },
        signal,
      }),
    );
  } catch (reason) {
    const timedOut =
      reason instanceof ConnectError && reason.code === Code.DeadlineExceeded;
    throw new ApiError(timedOut ? "TIMEOUT" : "NETWORK_ERROR", {}, traceId, {
      cause: reason,
    });
  }
  if (response.ok) {
    return;
  }
  const retryAfter = response.headers.get("Retry-After");
  if (response.status === 429 && retryAfter !== null) {
    throw new ApiError("RATE_LIMITED", { retry_after: retryAfter }, traceId);
  }
  throw new ApiError(codeOf(response.status), {}, traceId);
}

function codeOfStatus(status: number): ApiErrorCode {
  // A proxy answers these while no server is up.
  return status === 502 || status === 503 || status === 504
    ? "SERVICE_UNAVAILABLE"
    : "UNKNOWN";
}
