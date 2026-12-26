/** The parameter of a game's address that holds a locked game's code. */
const CODE_PARAM = "code";

/**
 * The code in an address's query, or null when it has none or a blank one.
 * The query is read as text and not from the router, which would read a code
 * that is valid JSON, such as a number, as that value.
 */
export function codeIn(search: string): string | null {
  const code = new URLSearchParams(search).get(CODE_PARAM);
  return code?.trim() ? code : null;
}

/** Whether an address's query has the code's parameter, blank or not. */
export function hasCodeParam(search: string): boolean {
  return new URLSearchParams(search).has(CODE_PARAM);
}

/** An address's query without the code, with its "?" unless it is empty. */
export function withoutCode(search: string): string {
  const query = new URLSearchParams(search);
  query.delete(CODE_PARAM);
  const rest = query.toString();
  return rest ? `?${rest}` : "";
}

/** The address that invites someone to a game, with its code if it has one. */
export function inviteLink(
  origin: string,
  gameId: bigint,
  joinCode: string,
): string {
  const address = `${origin}/games/${String(gameId)}`;
  return joinCode
    ? `${address}?${new URLSearchParams({ [CODE_PARAM]: joinCode }).toString()}`
    : address;
}
