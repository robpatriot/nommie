import { createTranslator } from "use-intl";
import { describe, expect, test } from "vitest";
import { ERROR_CODES } from "../api/apiError";
import { LOCALES } from "./locale";
import { MESSAGES } from "./messages";

const message = (locale: (typeof LOCALES)[number]) =>
  createTranslator({ locale, messages: MESSAGES[locale] })(
    "errors.NAME_STACKED_MARKS",
  );

describe.each(LOCALES)("the messages of %s", (locale) => {
  test("have a message for the error NAME_STACKED_MARKS", () => {
    expect(ERROR_CODES).toContain("NAME_STACKED_MARKS");
    expect(Object.keys(MESSAGES[locale].errors)).toContain(
      "NAME_STACKED_MARKS",
    );
    expect(message(locale)).not.toBe("");
    expect(message(locale)).not.toContain("{");
  });
});

test("every language words the message in its own way", () => {
  expect(new Set(LOCALES.map(message)).size).toBe(LOCALES.length);
});

test("the English message reads as agreed", () => {
  expect(message("en-GB")).toBe(
    "That name has too many accents stacked on one letter. Try it with fewer.",
  );
});
