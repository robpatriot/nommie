import { describe, expect, it } from "vitest";
import { AuditAction } from "../gen/nommie/v1/admin_pb";
import { Phase } from "../gen/nommie/v1/game_pb";
import { anAuditEntry } from "../test/admin";
import { aUser } from "../test/fakeServer";
import { auditView } from "./auditModel";

const ADA = aUser({ id: 1n, displayName: "Ada", admin: true });
const KIM = aUser({ id: 2n, displayName: "Kim" });

describe("the sentence", () => {
  it("names the actor and the target of a grant", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.GRANT_ADMIN,
        actor: ADA,
        target: KIM,
      }),
    );
    expect(view.sentence).toEqual({
      kind: "granted",
      actor: "Ada",
      target: "Kim",
    });
  });

  it("names the actor and the target of a revoke", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.REVOKE_ADMIN,
        actor: ADA,
        target: KIM,
      }),
    );
    expect(view.sentence).toEqual({
      kind: "revoked",
      actor: "Ada",
      target: "Kim",
    });
  });

  it("names the actor and the game of a deletion", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.DELETE_GAME,
        actor: ADA,
        target: null,
        gameId: 7n,
        gameName: "Friday",
      }),
    );
    expect(view.sentence).toEqual({
      kind: "deleted",
      actor: "Ada",
      game: "Friday",
    });
  });

  it("names the target of a bootstrap", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.BOOTSTRAP_ADMIN,
        actor: null,
        target: KIM,
      }),
    );
    expect(view.sentence).toEqual({ kind: "bootstrapped", target: "Kim" });
  });

  it("is the unknown one for a grant sent without a target", () => {
    const view = auditView(
      anAuditEntry({ action: AuditAction.GRANT_ADMIN, target: null }),
    );
    expect(view.sentence).toEqual({ kind: "unknown" });
  });
});

describe("the facts", () => {
  it("lists the actor first and then the target", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.GRANT_ADMIN,
        actor: ADA,
        target: KIM,
      }),
    );
    expect(view.people).toEqual([
      { name: "Ada", id: "1" },
      { name: "Kim", id: "2" },
    ]);
  });

  it.each([
    [Phase.PREGAME, "notStarted"],
    [Phase.BIDDING, "inProgress"],
    [Phase.TRUMP_SELECTION, "inProgress"],
    [Phase.PLAYING, "inProgress"],
    [Phase.FINISHED, "finished"],
    [Phase.UNSPECIFIED, null],
  ] as const)(
    "gives the state of a deleted game in phase %s as %s",
    (gamePhase, phase) => {
      const view = auditView(
        anAuditEntry({
          action: AuditAction.DELETE_GAME,
          target: null,
          gameId: 12n,
          gameName: "Friday",
          gamePhase,
        }),
      );
      expect(view.game).toEqual({ id: "12", phase });
    },
  );
});
