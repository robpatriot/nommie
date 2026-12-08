import { SIGN_IN_PATH } from "../api/auth";

/** The query parameter a failed sign-in comes back to `/` with. */
const FAILURE_PARAM = "sign_in_error";

const FAILURES = ["cancelled", "restricted", "unverified", "failed"] as const;
export type SignInFailure = (typeof FAILURES)[number];

/**
 * Why the last sign-in failed, from the page's query, or undefined if it did
 * not. A reason this page does not know is shown as `failed`.
 */
export function signInFailure(search: string): SignInFailure | undefined {
  const reason = new URLSearchParams(search).get(FAILURE_PARAM);
  if (reason === null) {
    return undefined;
  }
  return FAILURES.find((known) => known === reason) ?? "failed";
}

/**
 * Where the sign-in button goes: the server's sign-in, told to come back to
 * the page the person is on, without the report of a failed attempt.
 */
export function signInHref(pathname: string, search: string): string {
  const query = new URLSearchParams(search);
  query.delete(FAILURE_PARAM);
  const rest = query.toString();
  const returnTo = rest ? `${pathname}?${rest}` : pathname;
  return `${SIGN_IN_PATH}?${new URLSearchParams({ return_to: returnTo }).toString()}`;
}
