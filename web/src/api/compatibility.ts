/**
 * The header every call carries the page's compatibility number in. A server
 * whose number is higher refuses the call with `CLIENT_TOO_OLD`.
 */
export const COMPATIBILITY_HEADER = "X-Nommie-Compatibility";
