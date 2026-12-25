import { ApiError, type ApiErrorCode } from "./apiError";
import { newTraceId, TRACE_ID_HEADER } from "./traceId";

/** Where the browser goes to sign in; `docs/sign-in.md` describes the flow. */
export const SIGN_IN_PATH = "/api/auth/sign-in";
const SIGN_OUT_PATH = "/api/auth/sign-out";
const RENEW_SESSION_PATH = "/api/auth/renew-session";
const SIGN_OUT_ELSEWHERE_PATH = "/api/auth/sign-out-elsewhere";

/** Ends the session on the server. */
export async function signOut(): Promise<void> {
  await post(SIGN_OUT_PATH, codeOfStatus);
}

/**
 * Ends every other session of the person. This browser is given a new one
 * first, so that a copy of its old cookie is signed out with the rest. The
 * second call is made only once the browser holds the new session: the old
 * one's streams end with it, and are opened again with whatever it holds.
 */
export async function signOutElsewhere(): Promise<void> {
  // Unlike sign-out, these say 401 when the session has ended.
  const codeOf = (status: number): ApiErrorCode =>
    status === 401 ? "UNAUTHENTICATED" : codeOfStatus(status);
  await post(RENEW_SESSION_PATH, codeOf);
  await post(SIGN_OUT_ELSEWHERE_PATH, codeOf);
}

/**
 * Posts to a sign-in endpoint. They are plain HTTP, not calls of the API,
 * so their failures carry no ErrorDetail; they are given the same shape as a
 * call's from their HTTP status, by `codeOf`.
 */
async function post(
  path: string,
  codeOf: (status: number) => ApiErrorCode,
): Promise<void> {
  const traceId = newTraceId();
  let response: Response;
  try {
    response = await fetch(path, {
      method: "POST",
      credentials: "same-origin",
      headers: { [TRACE_ID_HEADER]: traceId },
    });
  } catch (reason) {
    throw new ApiError("NETWORK_ERROR", {}, traceId, { cause: reason });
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
