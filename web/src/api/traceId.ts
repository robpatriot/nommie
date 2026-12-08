/** The header a call and its response carry the trace id in. */
export const TRACE_ID_HEADER = "X-Trace-Id";

/**
 * A new trace id: 32 lower-case hex characters, the shape of a W3C trace id,
 * which the server accepts in place of one of its own.
 */
export function newTraceId(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}
