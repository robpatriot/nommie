import { createTranslator } from "use-intl";
import { describe, expect, it } from "vitest";
import type { Locale } from "./locale";
import { MESSAGES, type Messages } from "./messages";

/** Every text locked games put on screen. */
const KEYS = [
  "game.locked.title",
  "game.locked.description",
  "game.locked.code",
  "game.locked.enter",
  "game.locked.entering",
  "setup.code.title",
  "setup.code.description",
  "notice.codeNotCopied",
  "lobby.card.locked",
  "lobby.createDialog.locked",
  "lobby.createDialog.lockedHelper",
  "errors.GAME_LOCKED",
  "errors.WRONG_JOIN_CODE",
];

function textAt(messages: unknown, key: string): unknown {
  return key
    .split(".")
    .reduce<unknown>(
      (node, part) =>
        typeof node === "object" && node !== null
          ? (node as Record<string, unknown>)[part]
          : undefined,
      messages,
    );
}

describe("the texts of locked games", () => {
  const locales = Object.entries(MESSAGES) as [Locale, Messages][];

  it("are checked in all five languages", () => {
    expect(locales.map(([locale]) => locale).sort()).toEqual([
      "de-DE",
      "en-GB",
      "es-ES",
      "fr-FR",
      "it-IT",
    ]);
  });

  it.each(locales)("all exist in %s", (_locale, messages) => {
    for (const key of KEYS) {
      const text = textAt(messages, key);
      expect(typeof text === "string" && text.trim() !== "", key).toBe(true);
    }
  });

  it.each(locales)("give the code in %s", (locale, messages) => {
    const t = createTranslator({ locale, messages });

    expect(t("notice.codeNotCopied", { code: "K7M4" })).toContain("K7M4");
  });

  it("read in English as specified", () => {
    const t = createTranslator({
      locale: "en-GB",
      messages: MESSAGES["en-GB"],
    });

    expect(t("game.locked.title")).toBe("This game is locked");
    expect(t("game.locked.enter")).toBe("Enter");
    expect(t("errors.WRONG_JOIN_CODE")).toBe("That code isn’t right");
    expect(t("lobby.card.locked")).toBe("Locked");
    expect(t("lobby.createDialog.locked")).toBe("Require a join code");
    expect(t("setup.actions.copy")).toBe("Copy invite link");
  });
});
