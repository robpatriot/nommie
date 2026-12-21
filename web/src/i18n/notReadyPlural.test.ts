import { createTranslator } from "use-intl";
import { describe, expect, it } from "vitest";
import { MESSAGES } from "./messages";

// The verb agrees with the number of names listed when the viewer is not
// among them. The viewer's own name is in another branch, which needs no
// count.
const CASES = {
  "en-GB": {
    one: "Waiting for Ana to be ready",
    list: "Ana and Ben",
    many: "Waiting for Ana and Ben to be ready",
  },
  "fr-FR": {
    one: "En attente que Ana soit prêt",
    list: "Ana et Ben",
    many: "En attente que Ana et Ben soient prêts",
  },
  "de-DE": {
    one: "Warte darauf, dass Ana bereit ist",
    list: "Ana und Ben",
    many: "Warte darauf, dass Ana und Ben bereit sind",
  },
  "es-ES": {
    one: "Esperando a que Ana esté listo",
    list: "Ana y Ben",
    many: "Esperando a que Ana y Ben estén listos",
  },
  "it-IT": {
    one: "In attesa che Ana sia pronto",
    list: "Ana e Ben",
    many: "In attesa che Ana e Ben siano pronti",
  },
} as const;

describe("the status line for seats not yet ready", () => {
  it.each(
    Object.entries(CASES) as [
      keyof typeof CASES,
      (typeof CASES)[keyof typeof CASES],
    ][],
  )("agrees the verb with the names in %s", (locale, expected) => {
    const tr = createTranslator({
      locale,
      messages: MESSAGES[locale],
    });
    expect(
      tr("setup.status.notReady", { viewer: "other", n: 1, names: "Ana" }),
    ).toBe(expected.one);
    expect(
      tr("setup.status.notReady", {
        viewer: "other",
        n: 2,
        names: expected.list,
      }),
    ).toBe(expected.many);
  });
});
