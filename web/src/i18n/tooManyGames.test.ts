import { createTranslator } from "use-intl";
import { describe, expect, test } from "vitest";
import { ERROR_CODES } from "../api/apiError";
import { LOCALES } from "./locale";
import { MESSAGES } from "./messages";

const message = (locale: (typeof LOCALES)[number], limit: string) =>
  createTranslator({ locale, messages: MESSAGES[locale] })(
    "errors.TOO_MANY_GAMES",
    { limit },
  );

describe.each(LOCALES)("the messages of %s", (locale) => {
  test("have a message for the error TOO_MANY_GAMES", () => {
    expect(ERROR_CODES).toContain("TOO_MANY_GAMES");
    expect(Object.keys(MESSAGES[locale].errors)).toContain("TOO_MANY_GAMES");
  });

  test("show the limit they are given", () => {
    expect(message(locale, "7")).toContain("7");
    expect(message(locale, "7")).not.toContain("{");
    expect(message(locale, "35")).toContain("35");
  });
});

test("every language words the message in its own way", () => {
  const worded = LOCALES.map((locale) => message(locale, "7"));
  expect(new Set(worded).size).toBe(LOCALES.length);
});

test("the English message reads as agreed", () => {
  expect(message("en-GB", "20")).toBe(
    "You’re already in 20 games. Finish or delete one before starting or joining another.",
  );
});
