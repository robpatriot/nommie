import { describe, expect, it } from "vitest";
import { LOCALES, pickLocale } from "./locale";

describe("pickLocale", () => {
  it.each(LOCALES)("picks %s when it is named exactly", (locale) => {
    expect(pickLocale([locale])).toBe(locale);
  });

  it("picks the locale that shares the language when none is exact", () => {
    expect(pickLocale(["fr-CA"])).toBe("fr-FR");
    expect(pickLocale(["en-US"])).toBe("en-GB");
    expect(pickLocale(["de-AT"])).toBe("de-DE");
    expect(pickLocale(["es-MX"])).toBe("es-ES");
    expect(pickLocale(["it-CH"])).toBe("it-IT");
  });

  it("picks the locale of a bare language", () => {
    expect(pickLocale(["fr"])).toBe("fr-FR");
    expect(pickLocale(["de"])).toBe("de-DE");
  });

  it("takes the first language that matches, in order of preference", () => {
    expect(pickLocale(["de-DE", "fr-FR"])).toBe("de-DE");
    expect(pickLocale(["fr-FR", "de-DE"])).toBe("fr-FR");
  });

  it("lets the first language that matches decide, even by language only", () => {
    expect(pickLocale(["fr-CA", "de-DE"])).toBe("fr-FR");
    expect(pickLocale(["en-US", "de-DE"])).toBe("en-GB");
  });

  it("skips languages that match nothing", () => {
    expect(pickLocale(["ja-JP", "zh", "it-IT"])).toBe("it-IT");
    expect(pickLocale(["ja", "es-AR"])).toBe("es-ES");
  });

  it("falls back to en-GB with no match", () => {
    expect(pickLocale(["ja-JP", "zh-CN"])).toBe("en-GB");
  });

  it("falls back to en-GB with no languages", () => {
    expect(pickLocale([])).toBe("en-GB");
  });
});
