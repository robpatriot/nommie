import { expect, type Page } from "@playwright/test";

/** How long a page may wait for its next turn: the other person's and the AI players' moves. */
const TURN_LIMIT = 60_000;

/** The bids tried in order: one of them is always allowed (see playGame). */
const BIDS = [1, 0, 2];

/**
 * Plays the viewer's part of a game through the page's own controls until
 * the Game Over page shows. It holds no rule of the game: it takes the
 * first card the page offers and the first trump tile, and bids 1, then 0,
 * then 2, taking the first the page does not mark invalid. Of those one is
 * always allowed: the limit on bids of 0 bars only 0, the dealer's sum bars
 * one value, and the smallest hand has two cards.
 *
 * A held trick or round is ended with a key, as a person may, rather than
 * waited out.
 */
export async function playGame(page: Page): Promise<void> {
  const hold = page
    .getByRole("status")
    .filter({ hasText: /won the trick$|^Round \d+ is over$/ });
  const bid = page.getByRole("button", { name: "Submit bid", disabled: false });
  const trump = page.getByRole("button", { name: "Confirm trumps" });
  const hand = page.getByRole("list", { name: "Your hand" });
  const cards = hand.getByRole("button");
  const over = page.getByText("Game complete", { exact: true });

  for (;;) {
    await expect(hold.or(bid).or(trump).or(cards).or(over).first()).toBeVisible(
      { timeout: TURN_LIMIT },
    );

    if (await over.isVisible()) return;

    // A hold may end by itself at any moment, so its text is read without
    // waiting for it.
    const [held] = await hold.allTextContents();
    if (held !== undefined) {
      await page.keyboard.press("Escape");
      await expect(hold.filter({ hasText: held })).toHaveCount(0);
    } else if (await trump.isVisible()) {
      await page
        .getByRole("region", { name: "Select trumps" })
        .getByRole("button", { pressed: false })
        .first()
        .click();
      await trump.click();
      await expect(trump).toHaveCount(0);
    } else if (await bid.isVisible()) {
      const field = page.getByLabel("Your bid");
      for (const tricks of BIDS) {
        await field.fill(String(tricks));
        if ((await field.getAttribute("aria-invalid")) !== "true") break;
      }
      await bid.click();
      await expect(bid).toHaveCount(0);
    } else if (await cards.first().isVisible()) {
      // The hand's cards may stay buttons once the card is played: the
      // winner of a trick may lead the next while it is held. So the card
      // leaving the hand shows the move was made, and "Playing…" going that
      // the server's answer has come.
      const inHand = await hand.getByRole("listitem").count();
      await cards.first().click();
      await page.getByRole("button", { name: "Play card" }).click();
      await expect(hand.getByRole("listitem")).toHaveCount(inHand - 1);
      await expect(page.getByRole("button", { name: "Playing…" })).toHaveCount(
        0,
      );
    }
  }
}
