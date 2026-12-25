import { createTranslator } from "use-intl";
import { describe, expect, it } from "vitest";
import { LOCALES, type Locale } from "./locale";
import { MESSAGES } from "./messages";

const line = (locale: Locale, shown: number, total: number) =>
  createTranslator({ locale, messages: MESSAGES[locale] })(
    "lobby.lists.newestOnly",
    { shown, total },
  );

describe.each(LOCALES)("the line of a list cut short in %s", (locale) => {
  it("is a message of the locale's own", () => {
    expect(Object.keys(MESSAGES[locale].lobby.lists)).toContain("newestOnly");
  });

  it("names both numbers, as the locale writes numbers", () => {
    const written = new Intl.NumberFormat(locale);
    const text = line(locale, 200, 12345);
    expect(text).toContain(written.format(200));
    expect(text).toContain(written.format(12345));
    expect(text).not.toContain("{");
  });

  it("names whichever numbers it is given", () => {
    const text = line(locale, 7, 9);
    expect(text).toContain("7");
    expect(text).toContain("9");
  });
});

it("every language words the line in its own way", () => {
  const worded = LOCALES.map((locale) => line(locale, 200, 341));
  expect(new Set(worded).size).toBe(LOCALES.length);
});

it("reads as agreed in en-GB", () => {
  expect(line("en-GB", 200, 341)).toBe(
    "Showing the newest 200 of 341 games. Looking for a friend’s? Ask them for the invite link! 🔗",
  );
});

it("groups the thousands of a number in en-GB", () => {
  expect(line("en-GB", 200, 1341)).toContain(" 200 of 1,341 games");
});
