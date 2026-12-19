import { createTranslator } from "use-intl";
import { describe, expect, it } from "vitest";
import { MESSAGES } from "./messages";

const LOCALES = ["en-GB", "fr-FR", "de-DE", "es-ES", "it-IT"] as const;

describe("the score sheet's button", () => {
  it.each(LOCALES)(
    "reads as the score sheet's title in %s, which is not empty",
    (locale) => {
      const tr = createTranslator({ locale, messages: MESSAGES[locale] });
      const title = tr("table.history.title");
      expect(title.length).toBeGreaterThan(0);
      expect(tr("table.history.button")).toBe(title);
    },
  );

  it("reads Score sheet in en-GB", () => {
    const tr = createTranslator({
      locale: "en-GB",
      messages: MESSAGES["en-GB"],
    });
    expect(tr("table.history.button")).toBe("Score sheet");
  });
});
