import { createTranslator } from "use-intl";
import { describe, expect, test } from "vitest";
import { ERROR_CODES } from "../api/apiError";
import { LOCALES } from "./locale";
import { MESSAGES } from "./messages";

const message = (locale: (typeof LOCALES)[number]) =>
  createTranslator({ locale, messages: MESSAGES[locale] })(
    "errors.NAME_HIDDEN_CHARACTER",
  );

describe.each(LOCALES)("the messages of %s", (locale) => {
  test("have a message for the error NAME_HIDDEN_CHARACTER", () => {
    expect(ERROR_CODES).toContain("NAME_HIDDEN_CHARACTER");
    expect(Object.keys(MESSAGES[locale].errors)).toContain(
      "NAME_HIDDEN_CHARACTER",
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
    "That name has a hidden character we can’t use. Try typing it instead of pasting it.",
  );
});
