/** The longest pause the server accepts, in milliseconds. */
const MOST_MS = 10_000;

/**
 * A pause length typed as seconds, in whole milliseconds, or null when the
 * text is not one: optional spaces round one or two digits, optionally
 * followed by "." or "," and one digit, giving at most 10. Either mark is
 * taken, whatever the language shown.
 */
export function parseSeconds(text: string): number | null {
  const match = /^ *(\d{1,2})(?:[.,](\d))? *$/.exec(text);
  if (!match?.[1]) return null;
  const ms = Number(match[1]) * 1000 + Number(match[2] ?? "0") * 100;
  return ms <= MOST_MS ? ms : null;
}

/**
 * A pause length in seconds, with at most one decimal place, no trailing
 * zero and the decimal mark of `locale`: 1500 ms is "1.5" in en-GB and
 * "1,5" in fr-FR.
 */
export function formatSeconds(ms: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    maximumFractionDigits: 1,
    useGrouping: false,
  }).format(ms / 1000);
}
