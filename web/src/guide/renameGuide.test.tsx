// @vitest-environment jsdom
import { screen, within } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { describe, expect, it } from "vitest";
import { LOCALES } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp } from "../test/renderApp";

describe("the guide's sentence about renaming", () => {
  it.each(LOCALES)(
    "names the tile by its own label, in the Starting the Game topic, in %s",
    async (locale) => {
      const messages = MESSAGES[locale];
      const translate = createTranslator({ locale, messages });
      const label = translate("setup.actions.rename");
      const users: UserStreams = driveStreams();
      const server = createFakeServer({
        user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
        lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
      });
      renderApp({ server, path: "/guide", languages: [locale] });

      const title = await screen.findByRole("heading", {
        name: messages.guide.start.startingGame.title,
      });
      const topic = title.parentElement;
      if (!topic) throw new Error("no topic");
      const named = within(topic).getByText(label, { selector: "b, strong" });
      expect(named.closest("p")).not.toBeNull();
      // The sentence is a paragraph of its own, beside the description.
      expect(
        within(topic).getAllByText(label, { selector: "b, strong" }),
      ).toHaveLength(1);
    },
  );

  it.each(LOCALES)("is in the %s messages, with its label slot", (locale) => {
    const messages = MESSAGES[locale];
    expect(messages.guide.start.startingGame.rename).toContain("{rename}");
    expect(messages.setup.actions.rename.length).toBeGreaterThan(0);
    expect(messages.setup.actions.renameKicker.length).toBeGreaterThan(0);
    for (const key of Object.keys(MESSAGES["en-GB"].room.rename)) {
      expect(
        (messages.room.rename as Record<string, string>)[key]?.length,
        key,
      ).toBeGreaterThan(0);
    }
  });
});
