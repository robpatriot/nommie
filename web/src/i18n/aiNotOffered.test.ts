import { describe, expect, test } from "vitest";
import { ERROR_CODES } from "../api/apiError";
import { LOCALES } from "./locale";
import { MESSAGES } from "./messages";

describe.each(LOCALES)("the messages of %s", (locale) => {
  test("have a message for the error AI_NOT_OFFERED", () => {
    expect(ERROR_CODES).toContain("AI_NOT_OFFERED");
    const errors = (MESSAGES[locale] as { errors: Record<string, unknown> })
      .errors;
    const message = errors["AI_NOT_OFFERED"];
    expect(typeof message).toBe("string");
    expect((message as string).trim()).not.toBe("");
  });
});
