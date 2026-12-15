/** The largest game id: ids are 64-bit signed integers. */
const MAX_GAME_ID = 2n ** 63n - 1n;

/** A game id as an address gives it: digits only, above 0, and in range. */
export function parseGameId(text: string): bigint | null {
  if (!/^[0-9]+$/.test(text)) return null;
  const id = BigInt(text);
  return id > 0n && id <= MAX_GAME_ID ? id : null;
}
