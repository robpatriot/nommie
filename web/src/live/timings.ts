/**
 * The page's connection timings. The server sends a heartbeat after 10
 * seconds of silence, so these are set against that.
 */

/** A stream that has sent nothing for this long is torn down: two missed heartbeats and a margin. */
export const SILENCE_LIMIT_MS = 25_000;

/**
 * A stream that has sent nothing for this long when the page wakes is torn
 * down then. A healthy one is silent for a little over 10 s at most, so it is
 * left alone. When the device did not sleep, it also outlasts Chromium's 10 s,
 * as `FIRST_MESSAGE_LIMIT_MS` does.
 */
export const WAKE_SILENCE_LIMIT_MS = 12_000;

/**
 * A new stream that has sent nothing for this long is torn down. The server
 * sends every stream's first message as soon as it opens, so silence this
 * long means the path is dead. It is above 10 s because Chromium checks an
 * HTTP/2 connection only when a request starts on it more than 10 s after
 * the last byte arrived: the attempt that follows a silent one must start
 * that check, or it would reuse the dead connection.
 */
export const FIRST_MESSAGE_LIMIT_MS = 12_000;

/**
 * How long the page waits for the whole answer to a request before it gives
 * up. It is above the few seconds the server gives a call, and above 10 s
 * for the reason `FIRST_MESSAGE_LIMIT_MS` is: a retry must not reuse a dead
 * connection.
 */
export const CALL_LIMIT_MS = 12_000;

/** The first wait after a failure. Each wait after it is twice the one before. */
export const FIRST_RETRY_MS = 500;

/** The longest wait between attempts, before the jitter. */
export const RETRY_CAP_MS = 10_000;

/** Each wait is moved at random by up to this share of itself, either way. */
export const RETRY_JITTER = 0.25;

/**
 * How long the page may be without a working connection before the
 * "reconnecting" indicator shows, so that a server restarting for a deploy
 * shows nothing.
 */
export const INDICATOR_DELAY_MS = 2_000;

/**
 * How long a move may go unanswered before it is marked as still being
 * sent, so that a move the server answers promptly is never marked.
 */
export const SENDING_DELAY_MS = 1_000;

/** How long a notice stays on screen unless it is dismissed sooner. */
export const NOTICE_MS = 5_000;
