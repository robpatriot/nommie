import { expect, type Locator, type Page } from "@playwright/test";

/** How long a page may wait for its next turn: the other person's and the AI players' moves. */
const TURN_LIMIT = 60_000;

/** The bids tried in order: one of them is always allowed (see playGame). */
const BIDS = [1, 0, 2];

/**
 * The game's status line: whose turn it is, or what a hold shows. It is the
 * one status inside the page's main content; toasts and the reconnecting
 * indicator, which share its role, sit outside it.
 */
export function statusLine(page: Page): Locator {
  return page.getByRole("main").getByRole("status");
}

/** A held trick or round's status line. */
function holdOf(page: Page): Locator {
  return statusLine(page).filter({
    hasText: /won the trick$|^Round \d+ is over$/,
  });
}

/** The page's controls for the move it asks for. */
function controls(page: Page) {
  const hand = page.getByRole("list", { name: "Your hand" });
  return {
    bid: page.getByRole("button", { name: "Submit bid", disabled: false }),
    trump: page.getByRole("button", { name: "Confirm trumps" }),
    hand,
    cards: hand.getByRole("button"),
  };
}

/**
 * Plays the viewer's part of a game through the page's own controls until
 * the Game Over page shows. It holds no rule of the game: it takes the
 * first card the page offers and the first trump tile, and bids 1, then 0,
 * then 2, taking the first the page does not mark invalid. Of those one is
 * always allowed: the limit on bids of 0 bars only 0, the dealer's sum bars
 * one value, and the smallest hand has two cards.
 */
export function playGame(page: Page): Promise<void> {
  return playUntil(page, page.getByText("Game complete", { exact: true }));
}

/**
 * Plays the page's part as playGame does until `until` is visible. It looks
 * for `until` before every action, so a page that already shows it makes no
 * move.
 *
 * A held trick or round is ended with a key, as a person may, rather than
 * waited out.
 */
export async function playUntil(page: Page, until: Locator): Promise<void> {
  const hold = holdOf(page);
  const { bid, trump, cards } = controls(page);

  for (;;) {
    await expect(
      until.or(hold).or(bid).or(trump).or(cards).first(),
    ).toBeVisible({ timeout: TURN_LIMIT });

    if (await until.isVisible()) return;

    // A hold may end by itself at any moment, so its text is read without
    // waiting for it.
    const [held] = await hold.allTextContents();
    if (held !== undefined) {
      await page.keyboard.press("Escape");
      await expect(hold.filter({ hasText: held })).toHaveCount(0);
    } else if (await bid.or(trump).or(cards).first().isVisible()) {
      await makeMove(page);
    }
    // Otherwise a hold ended between the looks above: look again.
  }
}

/**
 * Makes the one move the page asks for (a bid, a choice of trumps or a
 * card) as playGame makes it, and returns once the page shows it made. It
 * ends no hold and makes no second move. The page must be showing
 * "Your turn to …".
 */
export async function makeMove(page: Page): Promise<void> {
  const { bid, trump, hand, cards } = controls(page);
  await expect(bid.or(trump).or(cards).first()).toBeVisible();

  if (await trump.isVisible()) {
    await page
      .getByRole("region", { name: "Select trumps" })
      .getByRole("button", { pressed: false })
      .first()
      .click();
    await trump.click();
    await expect(trump).toHaveCount(0);
  } else if (await bid.isVisible()) {
    await fillBid(page);
    await bid.click();
    await expect(bid).toHaveCount(0);
  } else {
    // The hand's cards may stay buttons once the card is played: the
    // winner of a trick may lead the next while it is held. So the card
    // leaving the hand shows the move was made, and "Playing…" going that
    // the server's answer has come.
    const inHand = await hand.getByRole("listitem").count();
    await cards.first().click();
    await page.getByRole("button", { name: "Play card" }).click();
    await expect(hand.getByRole("listitem")).toHaveCount(inHand - 1);
    await expect(page.getByRole("button", { name: "Playing…" })).toHaveCount(0);
  }
}

/**
 * Fills the bid field with the first of 1, 0 and 2 that the page does not
 * mark invalid (see playGame), and submits nothing.
 */
export async function fillBid(page: Page): Promise<void> {
  const field = page.getByLabel("Your bid");
  for (const tricks of BIDS) {
    await field.fill(String(tricks));
    if ((await field.getAttribute("aria-invalid")) !== "true") return;
  }
}
