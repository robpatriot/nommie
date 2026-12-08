/** The languages the app is written in. The first is the fallback. */
export const LOCALES = ["en-GB", "fr-FR", "de-DE", "es-ES", "it-IT"] as const;
export type Locale = (typeof LOCALES)[number];

export const DEFAULT_LOCALE: Locale = "en-GB";

/**
 * The locale to show, from the browser's languages in order of preference:
 * the first that names a locale exactly, or else shares its language, wins.
 * `fr-CA` gives `fr-FR` and `en-US` gives `en-GB`. With no match, en-GB.
 */
export function pickLocale(languages: readonly string[]): Locale {
  for (const language of languages) {
    const wanted = language.toLowerCase();
    const exact = LOCALES.find((locale) => locale.toLowerCase() === wanted);
    if (exact) {
      return exact;
    }
    const base = wanted.split("-")[0];
    const sameLanguage = LOCALES.find(
      (locale) => locale.split("-")[0]?.toLowerCase() === base,
    );
    if (sameLanguage) {
      return sameLanguage;
    }
  }
  return DEFAULT_LOCALE;
}
