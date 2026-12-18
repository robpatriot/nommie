import { describe, expect, it } from "vitest";
import { LOCALES } from "./locale";
import { MESSAGES } from "./messages";

describe("the reload prompt's messages", () => {
  it("are five locales, each with update.message, update.reload and update.later", () => {
    expect(LOCALES).toHaveLength(5);
    for (const locale of LOCALES) {
      const group = (MESSAGES[locale] as unknown as Record<string, unknown>)
        .update as Record<string, unknown> | undefined;
      for (const key of ["message", "reload", "later"]) {
        const text = group?.[key];
        expect(typeof text, `${locale} update.${key}`).toBe("string");
        expect(text, `${locale} update.${key}`).not.toBe("");
      }
    }
  });
});
