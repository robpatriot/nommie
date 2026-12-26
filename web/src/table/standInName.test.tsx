// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { createTranslator, IntlProvider } from "use-intl";
import { describe, expect, it } from "vitest";
import { Seat } from "../gen/nommie/v1/game_pb";
import { MESSAGES } from "../i18n/messages";
import { ai } from "../test/gameSnapshots";
import { Scoreboard } from "./Scoreboard";
import type { SeatView } from "./tableModel";

const t = createTranslator({ locale: "en-GB", messages: MESSAGES["en-GB"] });

describe("a stand-in in the scoreboard", () => {
  it("names the person, numbered as the seat's name gives it, in the line and the tooltip", () => {
    const kind = ai("Sam", { displayName: "Marvin" }).kind;
    if (kind.case !== "ai") throw new Error("not an AI");
    const seat: SeatView = {
      seat: Seat.SEAT_1,
      position: "bottom",
      name: { name: "Marvin", ai: true, standsInFor: "Sam (2)" },
      viewer: false,
      ai: kind.value,
      dealer: false,
      toAct: false,
      wonTrick: false,
      bid: null,
      won: null,
      total: 0,
      leading: false,
      result: null,
    };
    render(
      <IntlProvider locale="en-GB" messages={MESSAGES["en-GB"]}>
        <Scoreboard seats={[seat]} rounds={[]} />
      </IntlProvider>,
    );
    const label = t("setup.ai.player.versioned", {
      name: "Reckoner",
      version: "1.0",
    });
    expect(
      screen.getByText(
        t("setup.ai.player.standingIn", { label, name: "Sam (2)" }),
      ),
    ).toBeTruthy();
    expect(screen.getByText("Marvin").getAttribute("title")).toBe(
      t("table.standsIn", { name: "Sam (2)" }),
    );
  });
});
