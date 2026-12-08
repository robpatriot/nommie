import { ApiError, type ApiErrorCode } from "./apiError";
import { newTraceId, TRACE_ID_HEADER } from "./traceId";

/** Where the browser goes to sign in; `docs/sign-in.md` describes the flow. */
export const SIGN_IN_PATH = "/api/auth/sign-in";
const SIGN_OUT_PATH = "/api/auth/sign-out";

/**
 * Ends the session on the server. The sign-in endpoints are plain HTTP, not
 * calls of the API, so their failures carry no ErrorDetail; they are given
 * the same shape as a call's from their HTTP status.
 */
export async function signOut(): Promise<void> {
  const traceId = newTraceId();
  let response: Response;
  try {
    response = await fetch(SIGN_OUT_PATH, {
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
  throw new ApiError(codeOfStatus(response.status), {}, traceId);
}

function codeOfStatus(status: number): ApiErrorCode {
  // A proxy answers these while no server is up.
  return status === 502 || status === 503 || status === 504
    ? "SERVICE_UNAVAILABLE"
    : "UNKNOWN";
}
