import { describe, expect, it } from "vitest";
import { createTranslator } from "use-intl";
import { MESSAGES } from "./messages";

const LOCALES = ["de-DE", "en-GB", "es-ES", "fr-FR", "it-IT"] as const;

function lookup(root: unknown, path: string): unknown {
  let at: unknown = root;
  for (const part of path.split(".")) {
    if (typeof at !== "object" || at === null) return undefined;
    at = (at as Record<string, unknown>)[part];
  }
  return at;
}

describe("the messages for AI seat names", () => {
  it.each(LOCALES)("%s has no table.aiName and no table.aiFor", (locale) => {
    expect(lookup(MESSAGES[locale], "table.aiName")).toBeUndefined();
    expect(lookup(MESSAGES[locale], "table.aiFor")).toBeUndefined();
  });

  it.each(LOCALES)(
    "%s has the stand-in's tooltip and its line, each naming the original",
    (locale) => {
      const alone = lookup(MESSAGES[locale], "table.standsIn");
      const withLabel = lookup(MESSAGES[locale], "setup.ai.player.standingIn");
      expect(typeof alone).toBe("string");
      expect(typeof withLabel).toBe("string");
      expect(alone).toContain("{name}");
      expect(withLabel).toContain("{name}");
      expect(withLabel).toContain("{label}");
    },
  );

  it.each(LOCALES)(
    "%s says the tooltip and the line in its own words",
    (locale) => {
      const own = createTranslator({ locale, messages: MESSAGES[locale] });
      const english = createTranslator({
        locale: "en-GB",
        messages: MESSAGES["en-GB"],
      });
      const name = "Kim";
      const label = "Reckoner 2.0";
      if (locale !== "en-GB") {
        expect(own("table.standsIn", { name })).not.toBe(
          english("table.standsIn", { name }),
        );
        expect(own("setup.ai.player.standingIn", { label, name })).not.toBe(
          english("setup.ai.player.standingIn", { label, name }),
        );
      }
      expect(own("table.standsIn", { name })).toContain(name);
      expect(own("setup.ai.player.standingIn", { label, name })).toContain(
        label,
      );
    },
  );

  it("gives the English wording", () => {
    const english = createTranslator({
      locale: "en-GB",
      messages: MESSAGES["en-GB"],
    });
    expect(english("table.standsIn", { name: "Kim" })).toBe(
      "Standing in for Kim",
    );
    expect(
      english("setup.ai.player.standingIn", {
        label: "Reckoner 2.0",
        name: "Kim",
      }),
    ).toBe("Reckoner 2.0 · standing in for Kim");
  });
});
