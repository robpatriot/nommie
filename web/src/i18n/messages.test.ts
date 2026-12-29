// The parser use-intl itself runs, kept at use-intl's version, so that this
// check and the page read a message alike.
import {
  parse,
  TYPE,
  type MessageFormatElement,
} from "@formatjs/icu-messageformat-parser";
import { describe, expect, test } from "vitest";
import { ERROR_CODES } from "../api/apiError";
import { DEFAULT_LOCALE, LOCALES } from "./locale";
import { MESSAGES } from "./messages";

// Every locale has every message en-GB has, with the same placeholders, and
// en-GB has a message for every error code.

/** Every message of a locale, by its dotted key. */
function flatten(tree: unknown, prefix = ""): Map<string, string> {
  const flat = new Map<string, string>();
  for (const [key, value] of Object.entries(tree as Record<string, unknown>)) {
    const path = prefix ? `${prefix}.${key}` : key;
    if (typeof value === "string") {
      flat.set(path, value);
    } else {
      for (const entry of flatten(value, path)) {
        flat.set(...entry);
      }
    }
  }
  return flat;
}

/**
 * The names of a message's placeholders, with the options of each `select`
 * and `plural`, so that a branch missing from a translation is caught too.
 */
function placeholders(message: string): string[] {
  const found = new Set<string>();
  const walk = (elements: MessageFormatElement[]) => {
    for (const element of elements) {
      switch (element.type) {
        case TYPE.argument:
        case TYPE.number:
        case TYPE.date:
        case TYPE.time:
          found.add(element.value);
          break;
        case TYPE.select:
        case TYPE.plural:
          for (const [option, branch] of Object.entries(element.options)) {
            found.add(`${element.value}=${option}`);
            walk(branch.value);
          }
          break;
        case TYPE.tag:
          found.add(`<${element.value}>`);
          walk(element.children);
          break;
        default:
          break;
      }
    }
  };
  walk(parse(message));
  return [...found].sort();
}

const reference = flatten(MESSAGES[DEFAULT_LOCALE]);

describe.each(LOCALES)("the messages of %s", (locale) => {
  const messages = flatten(MESSAGES[locale]);

  test("have exactly the keys of en-GB", () => {
    expect([...messages.keys()].sort()).toEqual([...reference.keys()].sort());
  });

  test("are none of them empty", () => {
    for (const [key, message] of messages) {
      expect(message.trim(), key).not.toBe("");
    }
  });

  test("each parse and have the placeholders of en-GB", () => {
    for (const [key, message] of messages) {
      const expected = reference.get(key);
      if (expected === undefined) {
        continue;
      }
      expect(placeholders(message), key).toEqual(placeholders(expected));
    }
  });

  test("hold no straight apostrophe, which ICU reads as a quote", () => {
    for (const [key, message] of messages) {
      expect(message, key).not.toContain("'");
    }
  });
});

test("every error code has a message", () => {
  for (const code of ERROR_CODES) {
    expect(reference.has(`errors.${code}`), code).toBe(true);
  }
});
