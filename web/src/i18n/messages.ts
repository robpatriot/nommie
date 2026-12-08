import deDE from "./messages/de-DE.json";
import enGB from "./messages/en-GB.json";
import esES from "./messages/es-ES.json";
import frFR from "./messages/fr-FR.json";
import itIT from "./messages/it-IT.json";
import type { Locale } from "./locale";
// Loads use-intl's types, without which the augmentation below is refused.
import type {} from "use-intl";

/** The shape of every locale's messages: en-GB's, which the others follow. */
export type Messages = typeof enGB;

export const MESSAGES: Readonly<Record<Locale, Messages>> = {
  "en-GB": enGB,
  "fr-FR": frFR,
  "de-DE": deDE,
  "es-ES": esES,
  "it-IT": itIT,
};

// Gives every translation call its keys, so that a key en-GB lacks fails the
// type check.
declare module "use-intl" {
  interface AppConfig {
    Locale: Locale;
    Messages: Messages;
  }
}
