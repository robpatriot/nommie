import { createTranslator } from "use-intl";
import { describe, expect, it } from "vitest";
import { LOCALES } from "./locale";
import { MESSAGES } from "./messages";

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

describe("the messages of the lobby and the header", () => {
  it("do not contain the words home page, in en-GB", () => {
    for (const [key, message] of flatten(MESSAGES["en-GB"])) {
      expect(message.toLowerCase(), key).not.toContain("home page");
    }
  });

  it.each(LOCALES)("of the deleted home page are gone from %s", (locale) => {
    const keys = [...flatten(MESSAGES[locale]).keys()];
    expect(keys.filter((key) => key.startsWith("home."))).toEqual([]);
    expect(keys).not.toContain("notFound.home");
    expect(keys).not.toContain("game.home");
  });

  it.each(LOCALES)("of the new pages are all in %s", (locale) => {
    const keys = new Set(flatten(MESSAGES[locale]).keys());
    for (const key of [
      "notFound.lobby",
      "game.lobby",
      "notice.notJoinable",
      "header.brand.menu",
      "header.brand.lobby",
      "header.trail.label",
      "header.trail.game",
      "header.account.menu",
      "header.account.signedInAs",
      "header.nextGame.long",
      "header.nextGame.short",
      "header.nextGame.spoken",
      "header.signOut",
      "header.signingOut",
      "lobby.hero.kicker",
      "lobby.hero.title",
      "lobby.hero.description",
      "lobby.create",
      "lobby.search.label",
      "lobby.search.placeholder",
      "lobby.search.noMatches",
      "lobby.lists.mine.title",
      "lobby.lists.mine.empty",
      "lobby.lists.toJoin.title",
      "lobby.lists.toJoin.empty",
      "lobby.lists.toWatch.title",
      "lobby.lists.toWatch.empty",
    ]) {
      expect(keys.has(key), `${locale} lacks ${key}`).toBe(true);
    }
  });

  it("have the en-GB words the acceptance criteria quote", () => {
    const t = createTranslator({
      locale: "en-GB",
      messages: MESSAGES["en-GB"],
    });
    const quoted: readonly [string, string, Record<string, string>?][] = [
      ["lobby.hero.kicker", "Game Lobby"],
      ["lobby.hero.title", "Seat your table and deal the next hand."],
      [
        "lobby.hero.description",
        "Select a table, claim a seat, and begin the bidding once everyone is ready.",
      ],
      ["lobby.create", "Create game"],
      ["lobby.stats.joinable.label", "Joinable tables"],
      ["lobby.stats.seats.label", "Seats available"],
      ["lobby.stats.inProgress.label", "In progress"],
      ["lobby.stats.joinable.description", "Games not yet started"],
      ["lobby.stats.seats.description", "Across joinable tables"],
      ["lobby.stats.inProgress.description", "Games under way"],
      ["lobby.lists.mine.title", "My games"],
      ["lobby.lists.toJoin.title", "Games to join"],
      ["lobby.lists.toWatch.title", "Games to watch"],
      [
        "lobby.lists.mine.empty",
        "You’re not in any games. Join one or create your own.",
      ],
      [
        "lobby.lists.toJoin.empty",
        "No games available to join. Create one to get started!",
      ],
      ["lobby.lists.toWatch.empty", "No games currently in progress."],
      ["lobby.search.label", "Search games"],
      ["lobby.search.placeholder", "Search by game, player or ID"],
      ["lobby.search.noMatches", "No games match your search"],
      ["lobby.card.game", "Game 12", { id: "12" }],
      ["lobby.card.notStarted", "Not started"],
      ["lobby.card.inProgress", "In progress"],
      ["lobby.card.yourTurn", "Your turn"],
      ["lobby.card.players", "Players"],
      ["lobby.card.playerCount", "3 / 4", { n: "3" }],
      ["lobby.card.seatsOpen", "Seats open"],
      ["lobby.card.host", "Host"],
      ["lobby.card.created", "Created"],
      ["lobby.card.freeSeat", "Free seat"],
      [
        "lobby.card.aiSeat",
        "No seat is free. Joining takes the place of an AI player.",
      ],
      ["lobby.time.justNow", "just now"],
      ["lobby.time.minutes", "5m ago", { n: "5" }],
      ["lobby.time.hours", "5h ago", { n: "5" }],
      ["lobby.time.days", "5d ago", { n: "5" }],
      ["lobby.actions.goToGame", "Go to game"],
      ["lobby.actions.rejoin", "Rejoin"],
      ["lobby.actions.rejoining", "Rejoining…"],
      ["lobby.actions.join", "Join"],
      ["lobby.actions.joining", "Joining…"],
      ["lobby.actions.watch", "Watch"],
      ["lobby.actions.delete", "Delete"],
      ["lobby.actions.deleting", "Deleting…"],
      ["lobby.createDialog.title", "Name your game"],
      ["lobby.createDialog.kicker", "New table"],
      [
        "lobby.createDialog.description",
        "Give the table a name so your group knows where to sit.",
      ],
      ["lobby.createDialog.name", "Game name (optional)"],
      [
        "lobby.createDialog.helper",
        "Left blank, the game is named after its host.",
      ],
      ["lobby.createDialog.cancel", "Cancel"],
      ["lobby.createDialog.create", "Create game"],
      ["lobby.createDialog.creating", "Creating…"],
      ["header.brand.menu", "Nommie navigation menu"],
      ["header.brand.lobby", "Lobby"],
      ["header.trail.label", "Breadcrumb"],
      ["header.trail.game", "Game 12", { id: "12" }],
      ["header.account.menu", "Account menu, Ada", { name: "Ada" }],
      ["header.account.signedInAs", "Signed in as"],
      ["header.signOut", "Sign out"],
      ["header.signingOut", "Signing out…"],
      ["header.nextGame.spoken", "Next game, 3 waiting", { count: "3" }],
      ["notFound.lobby", "Go to the lobby"],
      ["game.lobby", "Go to the lobby"],
      [
        "notice.notJoinable",
        "“Table” is no longer open to join.",
        { name: "Table" },
      ],
    ];
    for (const [key, words, values] of quoted) {
      expect(t(key as never, values as never), key).toBe(words);
    }
  });
});
