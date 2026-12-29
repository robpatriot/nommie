import { expect, it } from "vitest";
import { LOCALES, pickLocale } from "./locale";

it.each(LOCALES)("picks %s when it is named exactly", (locale) => {
  expect(pickLocale([locale])).toBe(locale);
});

it("lets the first language that matches decide, even by language only", () => {
  expect(pickLocale(["ja-JP", "fr-CA", "de-DE"])).toBe("fr-FR");
});

it("falls back to en-GB with no match", () => {
  expect(pickLocale(["ja-JP", "zh-CN"])).toBe("en-GB");
  expect(pickLocale([])).toBe("en-GB");
});
